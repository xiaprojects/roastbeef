package sensors

// CompositeIMU pairs an IMU that has no magnetometer of its own (or whose own
// one is not used) with a standalone magnetometer. The gyro and accelerometer
// come from the IMU, the field from the magnetometer, so the rest of the
// daemon still sees one IMUReader.
type CompositeIMU struct {
	IMU IMUReader
	Mag MagReader
}

// NewCompositeIMU returns imu with its magnetometer readings taken from mag.
func NewCompositeIMU(imu IMUReader, mag MagReader) *CompositeIMU {
	return &CompositeIMU{IMU: imu, Mag: mag}
}

func (c *CompositeIMU) Read() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MagError error) {
	T, G1, G2, G3, A1, A2, A3, _, _, _, GAError, _ = c.IMU.Read()
	M1, M2, M3, MagError = c.Mag.ReadMag()
	return
}

func (c *CompositeIMU) ReadOne() (T int64, G1, G2, G3, A1, A2, A3, M1, M2, M3 float64, GAError, MagError error) {
	T, G1, G2, G3, A1, A2, A3, _, _, _, GAError, _ = c.IMU.ReadOne()
	M1, M2, M3, MagError = c.Mag.ReadMag()
	return
}

func (c *CompositeIMU) Close() {
	c.IMU.Close()
	c.Mag.Close()
}

// Temperature is the IMU's die temperature, 0 if it does not report one.
func (c *CompositeIMU) Temperature() float64 {
	if t, ok := c.IMU.(IMUTemperature); ok {
		return t.Temperature()
	}
	return 0
}

// Name names both chips, for the log.
func (c *CompositeIMU) Name() string { return "IMU + " + c.Mag.Name() }
