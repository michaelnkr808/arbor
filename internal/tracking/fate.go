package tracking

// Fate is what becomes of a record after one poll.
type Fate int

const (
	Running          Fate = iota // bound this poll: its misses reset
	Unchanged                    // no live claim, or Arbor is moving it: the poll says nothing about it
	Wait                         // can't be told this poll: no miss counted
	Missing                      // one more miss
	Ended                        // gone while this run watched (a kept record stays as an ended line)
	StoppedByRestart             // gone with a tmux server, or before this run saw it: R offers it
)

func (f Fate) String() string {
	return [...]string{"running", "unchanged", "wait", "missing", "ended", "stopped by a restart"}[f]
}

// FateFacts is what FateOf reads about one record after a poll.
type FateFacts struct {
	Bound       bool // a listing is bound to it this poll, in any project's list
	Unknown     bool // a listing's binding to it was Unknown
	Live        bool // it has a live claim
	Moving      bool // Arbor is stopping or starting it
	ProcAlive   bool // ps says its process (pid and start) still runs
	ProcKnown   bool // ps gave a clean answer about its process
	Misses      int  // misses before this poll
	MissesToEnd int  // how many polls in a row it takes
	SeenAlive   bool // this run saw it bound
	ServerSame  bool // the tmux server now is the one it was seen on; true when that can't be told (then it ended while Arbor watched, as before)
	CanResume   bool // a conversation to resume (an agent Arbor started in tmux)
}

// FateOf is the table "When does a record end?".
//
//	1  bound this poll                                          Running
//	2  no live claim                                            Unchanged
//	3  Arbor is moving it                                       Unchanged
//	4  a binding was Unknown                                    Wait
//	5  not bound, but its process still runs                    Wait
//	   (fewer misses than MissesToEnd)                          Missing
//	6  ps can't tell whether its process runs                   Wait (the miss counted, nothing decided)
//	7  not bound for MissesToEnd polls, gone, seen alive on
//	   the same tmux server                                     Ended
//	8  as 7, but the server changed or it was never seen
//	   alive, and it can be resumed                             StoppedByRestart
//
// A poll whose ps gave no clean answer still counts a miss (the agent is not
// listed either way); only the deciding poll needs a clean answer, so a
// record is never ended on a guess.
func FateOf(f FateFacts) Fate {
	switch {
	case f.Bound:
		return Running
	case !f.Live, f.Moving:
		return Unchanged
	case f.Unknown:
		return Wait
	case f.ProcAlive:
		return Wait
	case f.Misses+1 < f.MissesToEnd:
		return Missing
	case !f.ProcKnown:
		return Wait
	case f.CanResume && (!f.SeenAlive || !f.ServerSame):
		return StoppedByRestart
	}
	return Ended
}
