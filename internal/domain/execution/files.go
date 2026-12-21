package execution

type LineScan struct {
	Newlines       int64 `json:"newlines"`
	Start          int64 `json:"start"`
	End            int64 `json:"end"`
	FirstLineEnd   int64 `json:"firstLineEnd"`
	LastLineStart  int64 `json:"lastLineStart"`
	SelectedBytes  int64 `json:"selectedBytes"`
	FirstLineBytes int64 `json:"firstLineBytes"`
}

type ListOptions struct {
	Hidden, GitIgnore               *bool
	Exclude                         []string
	MaxEntries, MaxBytes, TimeoutMS *int
}
