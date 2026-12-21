package durable

import (
	"encoding/json"
	"errors"
	"slices"
	"unicode/utf8"
)

// SubmissionNotify identifies a pending submission in the same harness.
// The two IDs, unlike a live handle, remain usable after a restart.
type SubmissionNotify struct {
	ConversationID string
	SubmissionID   string
	Key            string
}

// Notify requests one delivery when the input carrying this address settles.
func (s Submission) Notify(key string) *SubmissionNotify {
	return &SubmissionNotify{ConversationID: s.conversation.id, SubmissionID: s.id, Key: key}
}

func (n SubmissionNotify) valid() bool {
	return n.ConversationID != "" && n.SubmissionID != "" && n.Key != "" &&
		utf8.ValidString(n.ConversationID) && utf8.ValidString(n.SubmissionID) && utf8.ValidString(n.Key)
}

type SettledSubmission struct {
	ConversationID string
	Result
}

// SubmissionSettled returns the built-in signal for completed or unanswered
// inputs. Withdrawal of an input still in the queue is not a settlement.
func SubmissionSettled() Signal[SettledSubmission] {
	return Signal[SettledSubmission]{name: "pi.submission-settled", version: 1, validate: validateSettlement}
}

func validateSettlement(s SettledSubmission) error {
	if s.ConversationID == "" || s.ID == "" {
		return ErrSignalInvalid
	}
	if s.Status == "done" && (s.Answer != nil || len(s.Output) > 0) ||
		s.Status == "unanswered" && s.Answer == nil && s.Reason != "" {
		return nil
	}
	return ErrSignalInvalid
}

type settlement struct {
	target SubmissionNotify
	result Result
}

// Add receivers to the same storage write as the settling conversations.
// Always consult pending writes first, including aborted and closed targets.
func (h *Harness) withSettlements(states []*checkpoint) ([]*checkpoint, error) {
	for _, source := range states {
		for _, delivery := range source.settlements {
			target := delivery.target
			i := slices.IndexFunc(states, func(s *checkpoint) bool { return s.ID == target.ConversationID })
			var receiver *checkpoint
			if i >= 0 {
				receiver = states[i]
			} else {
				state, err := h.read(target.ConversationID)
				if errors.Is(err, ErrNotFound) {
					continue
				}
				if err != nil {
					return nil, err
				}
				receiver = state
			}
			if receiver.checkSignalTarget(target.SubmissionID) != nil {
				continue
			}
			signal := SubmissionSettled()
			name, err := signal.key(target.Key)
			if err != nil {
				return nil, err
			}
			value, err := json.Marshal(SettledSubmission{ConversationID: source.ID, Result: delivery.result})
			if err != nil {
				return nil, err
			}
			_, changed := receiver.deliver(target.SubmissionID, name, signalMemo{Value: value, Version: signal.version})
			if changed && i < 0 {
				states = append(states, receiver)
			}
		}
		source.settlements = nil
	}
	return states, nil
}
