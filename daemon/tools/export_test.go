package tools

import (
	"io"
	"sync/atomic"
	"time"
)

// SetWhipperClockForTest swaps the whipper parser's clock with the
// provided function and returns a restore closure. Tests use this to
// produce deterministic ETA values without sleeping.
func SetWhipperClockForTest(now func() time.Time) (restore func()) {
	prev := whipperNow
	whipperNow = now
	return func() { whipperNow = prev }
}

// RedumperNowForTest / SetRedumperNowForTest swap the redumper parser's
// clock function. Same shape as the whipper variant; lets the derived
// speed + ETA tests use a deterministic clock without sleeping.
func RedumperNowForTest() func() time.Time { return redumperNow }
func SetRedumperNowForTest(now func() time.Time) {
	redumperNow = now
}

// ExportedParseMakeMKVMessage exposes parseMakeMKVMessage for the
// external _test package.
func ExportedParseMakeMKVMessage(payload string) string {
	return parseMakeMKVMessage(payload)
}

// SetMakeMKVNowForTest swaps the MakeMKV parser's clock with the
// provided function and returns a restore closure. Mirrors the
// whipper / redumper test seams.
func SetMakeMKVNowForTest(now func() time.Time) (restore func()) {
	prev := makemkvNow
	makemkvNow = now
	return func() { makemkvNow = prev }
}

// ParseWhipperStream runs the production parser over a single stream with
// its own announce-once flag and accumulator, returning the AccurateRip
// summary. Production goes through ParseWhipperStreams, which shares both
// across stdout + stderr.
func ParseWhipperStream(r io.Reader, sink Sink) WhipperResult {
	var announced atomic.Bool
	acc := &whipperAccumulator{accurateRip: make(map[int]int)}
	parseWhipperStreamShared(r, sink, &announced, acc)
	return WhipperResult{AccurateRip: acc.snapshot()}
}
