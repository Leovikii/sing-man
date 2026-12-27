package release

// State is shared by both hosts. Queue and lock bookkeeping stays on the server.
type State struct {
	ID                string `json:"id,omitempty"`
	State             string `json:"state"`
	Version           string `json:"version,omitempty"`
	Progress          int    `json:"progress,omitempty"`
	Error             string `json:"error,omitempty"`
	Notes             string `json:"notes,omitempty"`
	Preview           bool   `json:"preview"`
	AwaitingInstaller bool   `json:"awaitingInstaller,omitempty"`
}
