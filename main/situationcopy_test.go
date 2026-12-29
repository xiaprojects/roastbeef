/*
	situationcopy_test.go: the situation the displays get (/getSituation, /situation) is one
	consistent copy, with the same JSON as before, and sending it never holds up a sensor.

	Run with the race detector in CI: make check-race.
*/

package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/xiaprojects/goflying/ahrs"
	"golang.org/x/net/websocket"
)

// withSituationState is an empty situation with its locks, and no copy made before.
func withSituationState(t *testing.T) {
	t.Helper()
	withTrafficState(t)
	mag := MagnetometerDataMutex
	forget := func() {
		lastSituation.Lock()
		lastSituation.values, lastSituation.at = SituationData{}, nil
		lastSituation.Unlock()
	}
	t.Cleanup(func() { MagnetometerDataMutex = mag; forget() })
	forget()
	mySituation.muGPS, mySituation.muGPSPerformance, mySituation.muSatellite = &sync.Mutex{}, &sync.Mutex{}, &sync.Mutex{}
	mySituation.muBaro, mySituation.muAttitude, MagnetometerDataMutex = &sync.Mutex{}, &sync.Mutex{}, &sync.Mutex{}
}

func getSituation(t *testing.T) (s SituationData) {
	t.Helper()
	w := httptest.NewRecorder()
	handleSituationRequest(w, httptest.NewRequest("GET", "/getSituation", nil))
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatalf("%v in %q", err, w.Body.String())
	}
	return
}

// fillSituation gives every field of s a value of its own.
func fillSituation(s *SituationData) {
	n := 0
	var fill func(v reflect.Value)
	fill = func(v reflect.Value) {
		n++
		if v.Type() == reflect.TypeOf(time.Time{}) {
			v.Set(reflect.ValueOf(trafficT0.Add(time.Duration(n) * time.Millisecond)))
			return
		}
		switch v.Kind() {
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				if v.Type().Field(i).IsExported() {
					fill(v.Field(i))
				}
			}
		case reflect.String:
			v.SetString(string(rune('A' + n%26)))
		case reflect.Bool:
			v.SetBool(true)
		default:
			v.Set(reflect.ValueOf(n).Convert(v.Type()))
		}
	}
	fill(reflect.ValueOf(s).Elem())
}

// The JSON is byte for byte that of mySituation itself, which was sent before: no field
// lost, renamed or changed. Fails for a new field that is in no group.
// Covers: RB-HLR-SIT-220
func TestSituationCopySameJSON(t *testing.T) {
	withSituationState(t)
	for name, fill := range map[string]func(){"every field set": func() { fillSituation(&mySituation) }, "empty": func() {}} {
		fill()
		want, err := json.Marshal(&mySituation)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		handleSituationRequest(w, httptest.NewRequest("GET", "/getSituation", nil))
		if got := w.Body.String(); got != string(want)+"\n" {
			t.Errorf("%s:\ngot  %s\nwant %s", name, got, want)
		}
	}
}

// The values of each lock, written together, are always read together. With the race
// detector this fails on a handler that reads without the locks.
// Covers: RB-HLR-SIT-220
func TestSituationCopyValuesBelongTogether(t *testing.T) {
	withSituationState(t)
	stop := make(chan struct{})
	var writers sync.WaitGroup
	write := func(mu *sync.Mutex, set func(v float64)) {
		writers.Add(1)
		go func() {
			defer writers.Done()
			for v := 1.0; ; v++ {
				select {
				case <-stop:
					return
				default:
				}
				mu.Lock()
				set(v)
				mu.Unlock()
				time.Sleep(20 * time.Microsecond)
			}
		}()
	}
	at := func(v float64) time.Time { return trafficT0.Add(time.Duration(v) * time.Microsecond) }
	write(mySituation.muAttitude, func(v float64) {
		mySituation.AHRSPitch, mySituation.AHRSRoll, mySituation.AHRSLastAttitudeTime = v, v, at(v)
	})
	write(mySituation.muGPS, func(v float64) {
		mySituation.GPSGroundSpeed, mySituation.GPSLatitude, mySituation.GPSLastFixLocalTime = v, float32(v), at(v)
	})
	write(mySituation.muGPSPerformance, func(v float64) {
		mySituation.GPSTurnRate, mySituation.GPSPositionSampleRate = v, v
	})
	write(mySituation.muSatellite, func(v float64) {
		mySituation.GPSSatellites, mySituation.GPSSatellitesSeen = uint16(int(v)%60000), uint16(int(v)%60000)
	})
	write(mySituation.muBaro, func(v float64) {
		mySituation.BaroPressureAltitude, mySituation.BaroVerticalSpeed, mySituation.BaroLastMeasurementTime = float32(v), float32(v), at(v)
	})
	write(MagnetometerDataMutex, func(v float64) {
		mySituation.Magnetometer.X, mySituation.MagBody.X = v, v
	})
	var last SituationData
	for i := 0; i < 1000 && !t.Failed(); i++ {
		s := getSituation(t)
		if s.AHRSPitch != s.AHRSRoll || !s.AHRSLastAttitudeTime.Equal(at(s.AHRSPitch)) && s.AHRSPitch > 0 {
			t.Errorf("attitude of two samples: pitch %v roll %v at %v", s.AHRSPitch, s.AHRSRoll, s.AHRSLastAttitudeTime)
		}
		if float32(s.GPSGroundSpeed) != s.GPSLatitude || !s.GPSLastFixLocalTime.Equal(at(s.GPSGroundSpeed)) && s.GPSGroundSpeed > 0 {
			t.Errorf("GPS of two updates: speed %v latitude %v", s.GPSGroundSpeed, s.GPSLatitude)
		}
		if s.GPSTurnRate != s.GPSPositionSampleRate || s.GPSSatellites != s.GPSSatellitesSeen {
			t.Errorf("GPS turn %v rate %v, satellites %v of %v", s.GPSTurnRate, s.GPSPositionSampleRate, s.GPSSatellites, s.GPSSatellitesSeen)
		}
		if s.BaroPressureAltitude != s.BaroVerticalSpeed || !s.BaroLastMeasurementTime.Equal(at(float64(s.BaroPressureAltitude))) && s.BaroPressureAltitude > 0 {
			t.Errorf("barometer of two updates: altitude %v vertical speed %v", s.BaroPressureAltitude, s.BaroVerticalSpeed)
		}
		if s.Magnetometer.X != s.MagBody.X {
			t.Errorf("magnetometer of two samples: %v and %v", s.Magnetometer.X, s.MagBody.X)
		}
		last = s
	}
	close(stop)
	writers.Wait()
	if last.AHRSPitch == 0 || last.GPSGroundSpeed == 0 || last.BaroPressureAltitude == 0 {
		t.Errorf("the last copy has values that never moved: %+v", last)
	}
}

// Each lock in turn held for good: the message still comes at once, with the other values
// going on. The values behind the lock are first the last ones, then not valid.
// Covers: RB-HLR-SIT-230, RB-HLR-SIT-240
func TestSituationCopyLockHeld(t *testing.T) {
	attitudeValid := func(s SituationData) bool { return s.AHRSPitch != ahrs.Invalid }
	for _, c := range []struct {
		name  string
		lock  func() *sync.Mutex
		limit time.Duration
		valid func(s SituationData) bool
	}{
		{"attitude", func() *sync.Mutex { return mySituation.muAttitude }, time.Second, attitudeValid},
		{"GPS", func() *sync.Mutex { return mySituation.muGPS }, 3 * time.Second, func(s SituationData) bool { return s.GPSFixQuality > 0 }},
		{"satellites", func() *sync.Mutex { return mySituation.muSatellite }, 3 * time.Second, func(s SituationData) bool { return s.GPSSatellites > 0 }},
		{"GPS performance", func() *sync.Mutex { return mySituation.muGPSPerformance }, 3 * time.Second, func(s SituationData) bool { return s.GPSTurnRate != 0 }},
		{"magnetometer", func() *sync.Mutex { return MagnetometerDataMutex }, time.Second, func(s SituationData) bool { return s.MagBody.Valid }},
	} {
		t.Run(c.name, func(t *testing.T) {
			withSituationState(t)
			fillSituation(&mySituation)
			mySituation.AHRSLastAttitudeTime, mySituation.GPSLastFixLocalTime = stratuxClock.Time, stratuxClock.Time
			getSituation(t)

			held := c.lock()
			held.Lock()
			defer held.Unlock()
			step := func(d time.Duration) SituationData {
				stratuxClock.Time = stratuxClock.Time.Add(d)
				if c.name != "attitude" { // the attitude goes on
					mySituation.AHRSPitch, mySituation.AHRSLastAttitudeTime = mySituation.AHRSPitch+1, stratuxClock.Time
				}
				start := time.Now()
				s := getSituation(t)
				if took := time.Since(start); took > 60*time.Millisecond {
					t.Errorf("the message took %v", took)
				}
				if c.name != "attitude" && s.AHRSPitch != mySituation.AHRSPitch {
					t.Errorf("the attitude stopped: pitch %v, now %v", s.AHRSPitch, mySituation.AHRSPitch)
				}
				return s
			}
			if s := step(c.limit - 100*time.Millisecond); !c.valid(s) {
				t.Errorf("not valid before %v: %+v", c.limit, s)
			}
			s := step(100 * time.Millisecond)
			if c.valid(s) {
				t.Errorf("shown as current after %v: %+v", c.limit, s)
			}
			if c.name == "attitude" {
				for name, v := range map[string]float64{"roll": s.AHRSRoll, "gyro heading": s.AHRSGyroHeading, "magnetic heading": s.AHRSMagHeading,
					"slip": s.AHRSSlipSkid, "turn rate": s.AHRSTurnRate, "load factor": s.AHRSGLoad} {
					if v != ahrs.Invalid {
						t.Errorf("%s: %v, want not available", name, v)
					}
				}
			}
			if mySituation.AHRSPitch == ahrs.Invalid || mySituation.GPSFixQuality == 0 {
				t.Error("the situation itself was changed, not only the copy")
			}
		})
	}
}

// The age is that of the values, not of the copy: an attitude already 0.9 s old when it was
// last read is not shown for another second.
// Covers: RB-HLR-SIT-240
func TestSituationCopyLockHeldOldValues(t *testing.T) {
	withSituationState(t)
	fillSituation(&mySituation)
	mySituation.AHRSLastAttitudeTime = stratuxClock.Time.Add(-900 * time.Millisecond)
	getSituation(t)
	mySituation.muAttitude.Lock()
	defer mySituation.muAttitude.Unlock()
	stratuxClock.Time = stratuxClock.Time.Add(100 * time.Millisecond)
	if s := getSituation(t); s.AHRSPitch != ahrs.Invalid {
		t.Errorf("pitch %v, 1 s old and still shown", s.AHRSPitch)
	}
}

// Never read at all: not valid from the first message, not 0 degrees. And the barometer has
// no time, which the displays show as no barometer.
// Covers: RB-HLR-SIT-240
func TestSituationCopyLockHeldFromTheStart(t *testing.T) {
	withSituationState(t)
	mySituation.muAttitude.Lock()
	defer mySituation.muAttitude.Unlock()
	mySituation.muBaro.Lock()
	defer mySituation.muBaro.Unlock()
	if s := getSituation(t); s.AHRSPitch != ahrs.Invalid || s.AHRSRoll != ahrs.Invalid || !s.BaroLastMeasurementTime.IsZero() {
		t.Errorf("pitch %v roll %v barometer time %v", s.AHRSPitch, s.AHRSRoll, s.BaroLastMeasurementTime)
	}
}

// The time of the barometer stops with its values: the displays judge it by that.
// Covers: RB-HLR-SIT-240
func TestSituationCopyBaroLockHeld(t *testing.T) {
	withSituationState(t)
	fillSituation(&mySituation)
	before := getSituation(t)
	mySituation.muBaro.Lock()
	defer mySituation.muBaro.Unlock()
	mySituation.BaroPressureAltitude, mySituation.BaroLastMeasurementTime = 1, stratuxClock.Time.Add(time.Hour)
	if s := getSituation(t); s.BaroPressureAltitude != before.BaroPressureAltitude || !s.BaroLastMeasurementTime.Equal(before.BaroLastMeasurementTime) {
		t.Errorf("altitude %v of %v, want those of the last copy", s.BaroPressureAltitude, s.BaroLastMeasurementTime)
	}
}

// locksFree fails if a lock of the situation is held for a second.
func locksFree(t *testing.T) {
	t.Helper()
	for _, g := range situationGroups {
		if !lockWithin(g.lock(), time.Second) {
			t.Errorf("%s: locked while a client does not read", g.name)
			continue
		}
		g.lock().Unlock()
	}
}

type blockedWriter struct {
	header        http.Header
	writing, free chan struct{}
}

func (w *blockedWriter) Header() http.Header { return w.header }
func (w *blockedWriter) WriteHeader(int)     {}
func (w *blockedWriter) Write(p []byte) (int, error) {
	close(w.writing)
	<-w.free
	return len(p), nil
}

// onePipe is a listener with one connection.
type onePipe struct {
	net.Conn
	conns chan net.Conn
}

func (l *onePipe) Accept() (net.Conn, error) {
	c, ok := <-l.conns
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}
func (l *onePipe) Close() error   { return nil }
func (l *onePipe) Addr() net.Addr { return l.Conn.LocalAddr() }

// A client that asks and never reads: no lock is held, and another client is served.
// Covers: RB-HLR-SIT-230
func TestSituationClientThatDoesNotRead(t *testing.T) {
	withSituationState(t)
	w := &blockedWriter{http.Header{}, make(chan struct{}), make(chan struct{})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		handleSituationRequest(w, httptest.NewRequest("GET", "/getSituation", nil))
	}()
	<-w.writing
	locksFree(t)
	getSituation(t)
	close(w.free)
	<-done

	server, client := net.Pipe() // no buffer: the first message waits for the client
	l := &onePipe{server, make(chan net.Conn, 1)}
	l.conns <- server
	ended := make(chan struct{})
	go http.Serve(l, websocket.Handler(func(c *websocket.Conn) { defer close(ended); handleSituationWS(c) }))
	config, err := websocket.NewConfig("ws://localhost/situation", "http://localhost")
	if err != nil {
		t.Fatal(err)
	}
	ws, err := websocket.NewClient(config, client)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // into the first Write
	locksFree(t)
	getSituation(t)
	var s SituationData
	if err := websocket.JSON.Receive(ws, &s); err != nil {
		t.Errorf("the WebSocket: %v", err)
	}
	client.Close()
	close(l.conns)
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Error("the handler goes on after the client has gone")
	}
}
