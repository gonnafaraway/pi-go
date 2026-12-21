package coding

import (
	"context"
	"errors"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
)

func OpenLog(ctx context.Context, o config.Options, fullscreen bool) (*session.Log, error) {
	var err error
	if o.Resume {
		if o.NoSession || o.Continue || o.Session != "" || o.Fork != "" || o.Name != "" {
			return nil, errors.New("--resume conflicts with other session selectors or --name")
		}
		if !fullscreen {
			return nil, errors.New("--resume needs an interactive fullscreen terminal")
		}
	}
	var log *session.Log
	if o.Fork != "" {
		if o.Session != "" || o.NoSession || o.Continue {
			return nil, errors.New("--fork conflicts with other session selectors")
		}
		log, err = session.ForkFrom(ctx, o.Dir, o.Fork, o.SessionID)
	} else if o.SessionID != "" {
		log, err = session.OpenID(ctx, o.Dir, o.SessionID, o.NoSession)
	} else {
		if o.Session != "" && !o.NoSession {
			o.Session, err = session.Resolve(ctx, o.Dir, o.Session)
			if err != nil {
				return nil, err
			}
		}
		log, _, err = session.Open(o.Dir, o.Session, o.Continue, o.NoSession || o.Resume)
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
