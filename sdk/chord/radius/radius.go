// Package radius connects a Chord replica to the Radius session backup API.
package radius

import (
	gateway "github.com/gonnafaraway/pi-go/internal/api/integration/external/radius"
)

type (
	Access = gateway.Access
	Remote = gateway.Remote
	Error  = gateway.Error
	Page   = gateway.Page
)

var ErrMalformed = gateway.ErrMalformed
