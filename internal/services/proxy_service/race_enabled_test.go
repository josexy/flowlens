//go:build race

package proxyservice

// raceEnabled reports a race-detector build. Its runtime drops pooled objects
// at random, so tests that bound allocation through codec pools skip.
const raceEnabled = true
