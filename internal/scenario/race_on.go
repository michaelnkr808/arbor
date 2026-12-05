//go:build race

package scenario

// raceEnabled is true when the suite itself runs with -race: Arbor is then
// built with the race detector as well.
const raceEnabled = true
