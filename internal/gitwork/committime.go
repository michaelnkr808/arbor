package gitwork

import (
	"context"
	"errors"
	"strconv"
	"time"
)

// LastCommitTime is when the commit checked out in the work tree dir is in
// was made (its committer time). It only reads: git log -1 on HEAD, with the
// hardening every call here has. The Pipeline page says how long ago a
// branch last moved with it.
//
// HEAD is read, never a name the caller passes, so no branch name can be
// taken for an option. A folder with no commit yet is an error.
func (g *Git) LastCommitTime(ctx context.Context, dir string) (time.Time, error) {
	s, err := g.openRepoDir(ctx, dir)
	if err != nil {
		return time.Time{}, err
	}
	out, err := s.text(ctx, "log", "-1", "--format=%ct", "HEAD", "--")
	if err != nil {
		return time.Time{}, err
	}
	secs, err := strconv.ParseInt(out, 10, 64)
	if err != nil || secs <= 0 {
		return time.Time{}, errors.New("git gave no commit time")
	}
	return time.Unix(secs, 0), nil
}
