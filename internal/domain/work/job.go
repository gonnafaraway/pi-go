// Package work defines text jobs for explicitly configured agent workers.
package work

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

type Job struct {
	ID     string `json:"id"`
	Prompt string `json:"prompt"`
}

var _identifier = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

func ValidID(id string) bool { return _identifier.MatchString(id) }
func (j Job) Validate() error {
	if !ValidID(j.ID) || strings.TrimSpace(j.Prompt) == "" {
		return errors.New("expected a safe job ID and non-empty prompt")
	}
	return nil
}

// Execute may see a job more than once. Use Job.ID to deduplicate side effects.
type Execute func(context.Context, Job) (string, error)
