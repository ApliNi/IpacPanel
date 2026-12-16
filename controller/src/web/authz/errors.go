package authz

import (
	"errors"

	"IpacPanel/controller/src/msg"
)

var (
	ErrCSRFInvalid      = errors.New(msg.CSRFValidationFailed)
	ErrInstanceRequired = errors.New(msg.InstanceNameMissing)
	ErrInstanceNotFound = errors.New(msg.InstanceNotFound)
	ErrInvalidToken     = errors.New(msg.InvalidTokenLength)
)
