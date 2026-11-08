package plugins

// ViewFrame is the host-owned display payload returned by view/render.
// Exactly one of document or canvas is used according to mode.
type ViewFrame struct {
	Mode     string   `json:"mode"`
	Document Document `json:"document,omitempty"`
	Canvas   Canvas   `json:"canvas,omitempty"`
}
