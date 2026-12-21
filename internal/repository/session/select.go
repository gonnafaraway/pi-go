package session

import (
	"context"
	"errors"
)

// Selector describes how to open a journal. It never contains provider credentials.
type Selector struct {
	Dir, Session, SessionID, Fork, Name      string
	Resume, Continue, NoSession, Interactive bool
}

func OpenSelected(ctx context.Context, o Selector) (*Log, error) {
	var err error
	if o.Resume {
		if o.NoSession || o.Continue || o.Session != "" || o.Fork != "" || o.Name != "" {
			return nil, errors.New("--resume conflicts with other session selectors or --name")
		}
		if !o.Interactive {
			return nil, errors.New("--resume needs an interactive fullscreen terminal")
		}
	}
	var log *Log
	if o.Fork != "" {
		if o.Session != "" || o.NoSession || o.Continue {
			return nil, errors.New("--fork conflicts with other session selectors")
		}
		log, err = ForkFrom(ctx, o.Dir, o.Fork, o.SessionID)
	} else if o.SessionID != "" {
		log, err = OpenID(ctx, o.Dir, o.SessionID, o.NoSession)
	} else {
		if o.Session != "" && !o.NoSession {
			o.Session, err = Resolve(ctx, o.Dir, o.Session)
			if err != nil {
				return nil, err
			}
		}
		log, _, err = Open(o.Dir, o.Session, o.Continue, o.NoSession || o.Resume)
	}
	if err != nil {
		return nil, err
	}
	if o.Name != "" {
		if err := log.Rename(o.Name); err != nil {
			return nil, err
		}
	}
	return log, nil
}
