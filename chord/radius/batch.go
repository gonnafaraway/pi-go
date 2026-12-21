package radius

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/gonnafaraway/pi-go/chord/replica"
)

func validSeq(n int64) bool { return n >= 0 && n < 1<<53 }

func (r *Remote) GetBatch(ctx context.Context, id string, after int64) (io.ReadCloser, error) {
	if !validSeq(after) {
		return nil, errors.New("invalid batch sequence")
	}
	return r.get(ctx, id, fmt.Sprintf("/batches/%d", after))
}

func (r *Remote) GetSnapshot(ctx context.Context, id string, to int64) (io.ReadCloser, error) {
	if !validSeq(to) {
		return nil, errors.New("invalid snapshot sequence")
	}
	return r.get(ctx, id, fmt.Sprintf("/snapshots/%d", to))
}

// PutBatch streams the supplied gzip data once. The caller owns body.
func (r *Remote) PutBatch(
	ctx context.Context,
	id string,
	b replica.BatchInfo,
	body io.Reader,
) (replica.PutResult, error) {
	if !validSeq(b.After) || !validSeq(b.To) || b.After >= b.To || b.Folded || body == nil {
		return replica.PutResult{}, errors.New("invalid upload batch")
	}
	path := fmt.Sprintf("/batches/%d?to=%d", b.After, b.To)
	if b.Archive {
		path += "&archive=1"
	}
	resp, err := r.request(ctx, http.MethodPut, id, path, "application/gzip", struct{ io.Reader }{body})
	if err != nil {
		return replica.PutResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusCreated {
		return replica.PutResult{Type: "created"}, nil
	}
	failure, details := responseError(resp)
	if resp.StatusCode == http.StatusConflict {
		if result, ok := conflict(failure.Code, details); ok {
			return result, nil
		}
	}
	return replica.PutResult{}, failure
}

func conflict(code string, raw json.RawMessage) (replica.PutResult, bool) {
	var d struct {
		To     *int64  `json:"to"`
		Head   *int64  `json:"head"`
		Device *string `json:"device"`
	}
	if json.Unmarshal(raw, &d) != nil {
		return replica.PutResult{}, false
	}
	switch code {
	case "slot_taken":
		if d.To != nil && validSeq(*d.To) && d.Device != nil {
			return replica.PutResult{Type: "exists", To: *d.To, Device: *d.Device}, true
		}
	case "slot_content_mismatch":
		if d.To != nil && validSeq(*d.To) {
			return replica.PutResult{Type: "not_head", Head: d.To}, true
		}
	case "not_head", "next_id_regression":
		if d.Head != nil && validSeq(*d.Head) {
			return replica.PutResult{Type: "not_head", Head: d.Head}, true
		}
	}
	return replica.PutResult{}, false
}
