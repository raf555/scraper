package broadcast

import "errors"

var (
	ErrAlreadyClosed  = errors.New("broadcast: already closed")
	ErrMessageDropped = errors.New("broadcast: message dropped")
)
