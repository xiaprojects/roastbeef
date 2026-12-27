/*
	This file is part of RB.

	Copyright (C) 2026 XIAPROJECTS SRL

	This program is free software: you can redistribute it and/or modify
	it under the terms of the GNU Affero General Public License as published
	by the Free Software Foundation, version 3.

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
	GNU Affero General Public License for more details.

	You should have received a copy of the GNU Affero General Public License
	along with this program. If not, see <https://www.gnu.org/licenses/>.

	magswing.go: the axis discovery of the magnetometer, GET and POST /magnetometer/swing
	(RB-HLR-HDG-120, -130). The maths is common/magswing.go.

	start    needs a finished calibration, AUTOCAL off, and the aircraft on the ground
	mark     the unit is held still on north, then east, south and west: 2 s are averaged
	finish   proposes the mapping from the points taken
	apply    stores it: MagAxisMappingX/Y/Z, and the heading Offset 0
	cancel   ends it, nothing stored

	The attitude loop hands every sample to magSwing.sample(). The tilt of a point is taken
	from its gravity vector, not from the AHRS: the unit is still, and the AHRS may not have
	settled after the turn. The turn between points is the gyro rate about the vertical; its
	zero is taken again at every point, because a warm gyro would drift away in the minutes an
	aircraft is pushed round.

	Design: docs/tech-debt/magnetometer-setup.md
*/

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
	"github.com/xiaprojects/roastbeef/common"
)

const (
	magSwingHold       = 2 * time.Second
	magSwingMinSamples = 20              // usable magnetometer samples in a hold, of about 40
	magSwingMaxTurnDeg = 3.0             // during a hold, about any axis
	magSwingMaxGap     = time.Second     // without a sample the turn is not known any more
	magSwingTimeout    = 5 * time.Second // of a hold
	magSwingUpTime     = 0.5             // s, of the low pass on the vertical
	magSwingMinDip     = 10.0            // deg: nearer the equator than this the sign is not sure
)

var magSwingNames = [4]string{"north", "east", "south", "west"}

// magSwingHolding is a point being averaged.
type magSwingHolding struct {
	began          time.Time
	n, nMag        float64
	gyro, acc, mag [3]float64 // sums
	turned         [3]float64 // deg, body axes
	yaw0           float64
	done           chan error // buffered: nil when the point is taken
}

type magSwingState struct {
	mu     sync.Mutex
	active bool
	points [4]common.MagSwingPoint
	next   int // the point MARK takes, 4 when all are taken
	result *common.MagSwingResult
	reason string // why the last action was refused, or the discovery ended

	cal    MagnetometerData // the calibration and the cage it started with: a change ends it
	sensor [4]float64
	dip    float64
	hold   *magSwingHolding
	zero   [3]float64 // deg/s, gyro
	up     [3]float64 // body frame, low-passed
	yaw    float64    // deg, right positive
	last   time.Time
}

var magSwing magSwingState

// sameEnvelope reports whether q has the finished envelope of p.
func (p MagnetometerData) sameEnvelope(q MagnetometerData) bool {
	return q.settled() && p.MagMinX == q.MagMinX && p.MagMaxX == q.MagMaxX && p.MagMinY == q.MagMinY &&
		p.MagMaxY == q.MagMaxY && p.MagMinZ == q.MagMinZ && p.MagMaxZ == q.MagMaxZ
}

// end stops the discovery. Call with mu held.
func (s *magSwingState) end(why string) {
	s.active, s.result, s.reason = false, nil, why
	s.drop(errors.New(why))
}

// drop gives up the point being averaged, if any. Call with mu held.
func (s *magSwingState) drop(why error) {
	if s.hold != nil {
		s.hold.done <- why
		s.hold = nil
	}
}

// changed says what no longer is as at the start, "" if nothing. Call with mu held.
func (s *magSwingState) changed() string {
	MagnetometerDataMutex.Lock()
	same := s.cal.sameEnvelope(mySituation.Magnetometer)
	MagnetometerDataMutex.Unlock()
	if !same {
		return "the calibration changed: start again"
	}
	if globalSettings.SensorQuaternion != s.sensor {
		return "the cage or the trim of the AHRS changed: start again"
	}
	return ""
}

// sample takes one reading of the attitude loop: gyro in deg/s with its zero error, the
// calibrated accelerometer in g, and the magnetometer if it is usable. All in the chips' axes.
func (s *magSwingState) sample(t time.Time, gyro, acc, mag [3]float64, magOK bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active {
		return
	}
	if why := s.changed(); why != "" {
		s.end(why)
		return
	}
	dt := t.Sub(s.last)
	first := s.last.IsZero()
	if !first && dt == 0 {
		return // the loop is catching up
	}
	s.last = t
	ax, ay, az := common.QuaternionRotateVector(s.sensor, acc[0], acc[1], acc[2])
	if first {
		s.up = [3]float64{ax, ay, az}
		return
	}
	if dt < 0 || dt > magSwingMaxGap {
		s.end("the sensors were interrupted, the turn is not known any more: start again")
		return
	}
	sec := dt.Seconds()
	f := math.Min(1, sec/magSwingUpTime)
	for i, a := range [3]float64{ax, ay, az} {
		s.up[i] += f * (a - s.up[i])
	}
	var rate [3]float64
	rate[0], rate[1], rate[2] = common.QuaternionRotateVector(s.sensor, gyro[0]-s.zero[0], gyro[1]-s.zero[1], gyro[2]-s.zero[2])
	if g := math.Sqrt(s.up[0]*s.up[0] + s.up[1]*s.up[1] + s.up[2]*s.up[2]); g > 0.5 {
		// About the upward vertical positive is a left turn.
		s.yaw -= (rate[0]*s.up[0] + rate[1]*s.up[1] + rate[2]*s.up[2]) / g * sec
	}

	h := s.hold
	if h == nil {
		return
	}
	if h.began.IsZero() {
		h.began, h.yaw0 = t, s.yaw
	}
	h.n++
	for i := range rate {
		h.turned[i] += rate[i] * sec
		h.gyro[i] += gyro[i]
		h.acc[i] += acc[i]
		if magOK {
			h.mag[i] += mag[i]
		}
	}
	if magOK {
		h.nMag++
	}
	if turned := math.Sqrt(h.turned[0]*h.turned[0] + h.turned[1]*h.turned[1] + h.turned[2]*h.turned[2]); turned > magSwingMaxTurnDeg {
		s.drop(errors.New("the unit moved: hold it still and mark again. If it was still, calibrate the gyro first"))
		return
	}
	if t.Sub(h.began) < magSwingHold {
		return
	}
	s.drop(s.take(h))
}

// take makes the point of a finished hold, or says why not. Call with mu held.
func (s *magSwingState) take(h *magSwingHolding) error {
	if h.nMag < magSwingMinSamples {
		return errors.New("the magnetometer gave no steady field: mark again")
	}
	p := common.MagSwingPoint{Yaw: (h.yaw0 + s.yaw) / 2, Taken: true}
	for i := range p.Raw {
		p.Raw[i] = h.mag[i] / h.nMag
	}
	x, y, z := common.QuaternionRotateVector(s.sensor, h.acc[0]/h.n, h.acc[1]/h.n, h.acc[2]/h.n)
	g := math.Sqrt(x*x + y*y + z*z)
	if math.Abs(g-1) > 0.1 {
		return errors.New("the unit moved: hold it still and mark again")
	}
	p.Roll, p.Pitch = math.Atan2(y, z)*180/math.Pi, math.Asin(x/g)*180/math.Pi
	if !common.MagSwingLevel(p.Pitch, p.Roll) {
		return fmt.Errorf("not level: pitch %.0f°, roll %.0f°. Level it and mark again", p.Pitch, p.Roll)
	}
	if s.next > 0 {
		if turn := p.Yaw - s.points[s.next-1].Yaw; !common.MagSwingQuarterTurn(turn) {
			way := "right"
			if turn < 0 {
				way = "left"
			}
			return fmt.Errorf("the gyro saw a turn of %.0f° to the %s: turn right by 90° from %s to %s and mark again",
				math.Abs(turn), way, magSwingNames[s.next-1], magSwingNames[s.next])
		}
	}
	for i := range s.zero {
		s.zero[i] = h.gyro[i] / h.n // it was still: this is the gyro's zero now
	}
	s.points[s.next] = p
	s.next++
	s.result = nil // of fewer points
	return nil
}

// magSwingDip is the dip expected here, deg, its sign being what counts, 0 near the magnetic
// equator. ok is false when neither MagDip nor a GPS fix since the start tells it.
func magSwingDip() (dip float64, ok bool) {
	dip = globalSettings.MagDip
	if dip == 0 {
		mySituation.muGPS.Lock()
		lat, lng, fix := mySituation.GPSLatitude, mySituation.GPSLongitude, !mySituation.GPSLastFixLocalTime.IsZero()
		mySituation.muGPS.Unlock()
		if !fix {
			return 0, false
		}
		if _, dip, ok = localMagField(lat, lng); !ok {
			return 0, false
		}
	}
	if math.Abs(dip) < magSwingMinDip {
		dip = 0
	}
	return dip, true
}

func (s *magSwingState) start() error {
	if !globalSettings.IMU_Sensor_Enabled || !globalStatus.IMUConnected {
		return errors.New("no IMU connected")
	}
	if !common.QuaternionIsSet(globalSettings.SensorQuaternion) {
		return errors.New("the AHRS is not caged yet: set level first")
	}
	if why := notOnGround(); why != "" {
		return errors.New("on the ground only: " + why)
	}
	dip, ok := magSwingDip()
	if !ok {
		return errors.New("the position is not known: wait for a GPS fix, or set MagDip")
	}
	MagnetometerDataMutex.Lock()
	live := mySituation.Magnetometer
	MagnetometerDataMutex.Unlock()
	if !live.calibrated() {
		return errors.New("calibrate the magnetometer first")
	}
	if live.AutoCal {
		return errors.New("turn AUTOCAL off first: the calibration must not change meanwhile")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.end("started again")
	s.active, s.reason, s.next, s.points = true, "", 0, [4]common.MagSwingPoint{}
	s.cal, s.sensor, s.dip, s.zero = live, globalSettings.SensorQuaternion, dip, globalSettings.D
	s.yaw, s.last = 0, time.Time{}
	return nil
}

var errMagSwingIdle = errors.New("no axis discovery in progress: start it first")

// mark averages the next point and returns once it is taken or refused.
func (s *magSwingState) mark() error {
	if why := notOnGround(); why != "" {
		return errors.New("on the ground only: " + why)
	}
	s.mu.Lock()
	var err error
	switch {
	case !s.active:
		err = errMagSwingIdle
	case s.hold != nil:
		err = errors.New("a point is being taken: wait")
	case s.next >= len(s.points):
		err = errors.New("all four points are taken: finish")
	}
	if err != nil {
		s.mu.Unlock()
		return err
	}
	h := &magSwingHolding{done: make(chan error, 1)}
	s.hold = h
	s.mu.Unlock()
	select {
	case err = <-h.done:
	case <-time.After(magSwingTimeout):
		s.mu.Lock()
		if s.hold == h {
			s.drop(errors.New("no samples from the sensors"))
		}
		s.mu.Unlock()
		err = <-h.done
	}
	return err
}

func (s *magSwingState) finish() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active {
		return errMagSwingIdle
	}
	if s.hold != nil {
		return errors.New("a point is being taken: wait")
	}
	cal := common.MagCalibration{
		Centre: [3]float64{(s.cal.MagMaxX + s.cal.MagMinX) / 2, (s.cal.MagMaxY + s.cal.MagMinY) / 2, (s.cal.MagMaxZ + s.cal.MagMinZ) / 2},
		Semi:   [3]float64{(s.cal.MagMaxX - s.cal.MagMinX) / 2, (s.cal.MagMaxY - s.cal.MagMinY) / 2, (s.cal.MagMaxZ - s.cal.MagMinZ) / 2},
	}
	s.result = nil
	r, fault := common.MagSwing(cal, s.sensor, s.points, s.dip)
	log.Printf("AHRS Info: magnetometer axis discovery: fault %d, %+v from %+v\n", fault, r, s.points)
	switch fault {
	case common.MagSwingOK:
		s.result = &r
		return nil
	case common.MagSwingFew:
		return errors.New("mark at least two points, north and east")
	case common.MagSwingUnclear:
		return errors.New("two orientations fit: mark all four points, more exactly")
	case common.MagSwingMirrored:
		return errors.New("the axes are a mirror image, which no board can be: a fault in the sensor's driver, please report it. Or MagDip has the wrong sign")
	default: // the other faults were refused at start and at each point
		return fmt.Errorf("no orientation fits, the closest is %.0f° off: metal nearby, a bad calibration, or the points were not north, east, south and west", r.ErrDeg)
	}
}

// MagAxisMappingSource
const (
	magAxesDiscovered = "discovered"
	magAxesManual     = "manual"
)

// setMagAxisMapping takes the three rows as one, so that the compass never runs on a part of
// them, and realigns it at once. All-zero rows are the identity. Anything else that is not a
// rotation is refused and the mapping stays. The caller saves the settings.
//
// Requirement: RB-HLR-HDG-150
func setMagAxisMapping(rows [3][3]float64, source string) error {
	if rows != [3][3]float64{} && !common.IsRotationMatrix(rows) {
		return fmt.Errorf("%v refused, not a rotation: an axis twice, or a mirror image", rows)
	}
	mySituation.muAttitude.Lock() // before MagnetometerDataMutex, as the sensor loop nests them
	MagnetometerDataMutex.Lock()
	defer mySituation.muAttitude.Unlock()
	defer MagnetometerDataMutex.Unlock()
	globalSettings.MagAxisMappingX, globalSettings.MagAxisMappingY, globalSettings.MagAxisMappingZ = rows[0], rows[1], rows[2]
	globalSettings.MagAxisMappingSource = source
	globalSettings.MagSensorQuaternion = makeMagOrientationQuaternion()
	internalMagHeading = ahrs.Invalid // the next heading is not smoothed from the old one
	return nil
}

func (s *magSwingState) apply() error {
	if why := notOnGround(); why != "" {
		return errors.New("on the ground only: " + why)
	}
	s.mu.Lock()
	if !s.active {
		s.mu.Unlock()
		return errMagSwingIdle
	}
	if s.result == nil {
		s.mu.Unlock()
		return errors.New("nothing to apply: finish first")
	}
	if why := s.changed(); why != "" {
		s.end(why)
		s.mu.Unlock()
		return errors.New(why)
	}
	rows := s.result.Rows
	mySituation.muAttitude.Lock() // before MagnetometerDataMutex, as the sensor loop nests them
	MagnetometerDataMutex.Lock()
	globalSettings.MagCalibration.Offset, mySituation.Magnetometer.Offset = 0, 0 // the skew is in the rows
	MagnetometerDataMutex.Unlock()
	mySituation.muAttitude.Unlock()
	if err := setMagAxisMapping(rows, magAxesDiscovered); err != nil { // after the offset: it restarts the heading
		s.mu.Unlock()
		return err
	}
	s.end("")
	s.mu.Unlock()
	log.Printf("AHRS Info: magnetometer axes set to %v, aligned to quaternion %v\n", rows, globalSettings.MagSensorQuaternion)
	saveSettings()
	return nil
}

func (s *magSwingState) cancel() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active {
		return errMagSwingIdle
	}
	s.end("cancelled")
	return nil
}

type magSwingPointJSON struct {
	Name        string
	Taken       bool
	Pitch, Roll float64
	Turn        float64 // deg right since the point before, by the gyro
}

// json is the answer of /magnetometer/swing.
func (s *magSwingState) json() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := struct {
		Active, Holding bool
		Next            string  // the point to mark, "" when all are taken
		Turned          float64 // deg right since the last point taken, now
		Points          [4]magSwingPointJSON
		Result          *common.MagSwingResult // of finish; null without one
		Reason          string                 // why the last action was refused, or the discovery ended
	}{Active: s.active, Holding: s.hold != nil, Result: s.result, Reason: s.reason}
	if s.active && s.next < len(s.points) {
		out.Next = magSwingNames[s.next]
		if s.next > 0 {
			out.Turned = s.yaw - s.points[s.next-1].Yaw
		}
	}
	for k, p := range s.points {
		out.Points[k] = magSwingPointJSON{Name: magSwingNames[k], Taken: p.Taken, Pitch: p.Pitch, Roll: p.Roll}
		if k > 0 && p.Taken {
			out.Points[k].Turn = p.Yaw - s.points[k-1].Yaw
		}
	}
	return json.Marshal(out)
}

// handleMagnetometerSwing: GET the state, POST {"Action": "start"}. 200 with the state, 409
// with the reason when the action is refused, 400 for a bad request.
func handleMagnetometerSwing(w http.ResponseWriter, r *http.Request) {
	setNoCache(w)
	setJSONHeaders(w)
	w.Header().Set("Access-Control-Allow-Method", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Origin, X-Requested-With, Content-Type, Accept")
	switch r.Method {
	case "OPTIONS":
		return
	case "GET":
	case "POST":
		var msg struct{ Action string }
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			http.Error(w, "bad JSON: "+err.Error(), http.StatusBadRequest)
			return
		}
		do, ok := map[string]func() error{"start": magSwing.start, "mark": magSwing.mark, "finish": magSwing.finish,
			"apply": magSwing.apply, "cancel": magSwing.cancel}[msg.Action]
		if !ok {
			http.Error(w, "unknown Action: start, mark, finish, apply or cancel", http.StatusBadRequest)
			return
		}
		if err := do(); err != nil {
			magSwing.mu.Lock()
			magSwing.reason = err.Error()
			magSwing.mu.Unlock()
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		magSwing.mu.Lock()
		if msg.Action != "cancel" {
			magSwing.reason = ""
		}
		magSwing.mu.Unlock()
	default:
		http.Error(w, "GET or POST only", http.StatusMethodNotAllowed)
		return
	}
	b, err := magSwing.json()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	fmt.Fprintf(w, "%s\n", b)
}
