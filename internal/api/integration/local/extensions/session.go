package extensions

import (
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

// Bind the current journal on initial load, reload and branch switches.
// The VM only receives JSON copies, never the Go journal or its file handles.
func (s *Set) SetJournal(j chat.Journal) {
	log, _ := j.(*session.Log)
	for _, module := range s.modules {
		module.log = log
	}
}

type sessionArgs struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Label      string          `json:"label"`
	CustomType string          `json:"customType"`
	Data       json.RawMessage `json:"data"`
}

func (r *runtime) sessionCall(method, raw string) string {
	var args sessionArgs
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return `{"error":"invalid session arguments"}`
	}
	value, err := r.sessionValue(method, args)
	if err != nil {
		value = object{"error": err.Error()}
	} else {
		value = object{"value": value}
	}
	data, err := json.Marshal(value)
	if err != nil {
		return `{"error":"cannot serialize session result"}`
	}
	return string(data)
}

func (r *runtime) sessionValue(method string, args sessionArgs) (any, error) {
	if method == "findModel" {
		if r.findModel != nil {
			if model, ok := r.findModel(args.Name, args.ID); ok {
				model.Headers = nil
				return model, nil
			}
		}
		return nil, nil
	}
	if r.servers != nil {
		switch method {
		case "registerMcpServer":
			if err := r.servers.Register(r.file, args.Name, args.Data); err != nil {
				return nil, err
			}
			r.recordMCPChange()
			return nil, nil
		case "unregisterMcpServer":
			if r.servers.Unregister(r.file, args.Name) {
				r.recordMCPChange()
			}
			return nil, nil
		case "getMcpServers":
			return r.servers.List(), nil
		}
	}
	log := r.log
	if log == nil {
		return nil, errors.New("session is unavailable before session_start")
	}
	switch method {
	case "getHeader":
		return log.Header(), nil
	case "getCwd":
		if cwd := log.Header().CWD; cwd != "" {
			return cwd, nil
		}
		return r.cwd, nil
	case "getSessionDir":
		if log.Path == "" {
			return "", nil
		}
		return filepath.Dir(log.Path), nil
	case "getSessionId":
		return log.ID, nil
	case "getSessionFile":
		return log.Path, nil
	case "getLeafId":
		return log.Leaf(), nil
	case "getLeafEntry":
		if id := log.Leaf(); id != nil {
			return log.FindEntry(*id), nil
		}
		return nil, nil
	case "getEntry":
		return log.FindEntry(args.ID), nil
	case "getEntries":
		return log.Entries("")
	case "getBranch":
		return log.Branch(args.ID), nil
	case "getTree":
		return log.Tree(), nil
	case "getLabel":
		return log.Labels()[args.ID], nil
	case "getSessionName":
		return log.Name, nil
	case "appendEntry":
		return nil, log.AppendCustom(args.CustomType, args.Data)
	case "setSessionName":
		return nil, log.Rename(args.Name)
	case "setLabel":
		return nil, log.LabelEntry(args.ID, args.Label)
	default:
		return nil, errors.New("unsupported session operation")
	}
}
