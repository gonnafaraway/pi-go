package execution

import (
	"os"
	"sync"
	"syscall"
)

// Requests arrive in wire order. One writer drains each queue so a program
// that stops reading cannot stall cancellation or other requests.
type processSet struct {
	mu     sync.Mutex
	inputs map[uint32]*processInput
}

type processInput struct {
	queue   [][]byte
	closing bool
	ready   chan struct{}
}

func (s *processSet) control(q operation, data []byte) (object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.inputs[q.Target]
	if in == nil {
		return nil, syscall.EBADF
	}
	if in.closing {
		return object{}, nil
	}
	if q.Op == "processCloseStdin" {
		in.closing = true
	} else if len(data) != 0 {
		in.queue = append(in.queue, data)
	}
	select {
	case in.ready <- struct{}{}:
	default:
	}
	return object{}, nil
}

func (s *processSet) remove(id uint32, in *processInput) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inputs[id] == in {
		delete(s.inputs, id)
		close(in.ready)
	}
}

func (s *processSet) writeInput(id uint32, in *processInput, pipe *os.File) {
	defer func() { _ = pipe.Close() }()
	defer s.remove(id, in)
	for range in.ready {
		s.mu.Lock()
		batch, closing := in.queue, in.closing
		in.queue = nil
		s.mu.Unlock()
		for _, data := range batch {
			if _, err := pipe.Write(data); err != nil {
				return
			}
		}
		if closing {
			return
		}
	}
}
