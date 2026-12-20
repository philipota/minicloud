package server

import "errors"

var (
	errTooManyFlows = errors.New("trop de flux OIDC en attente")
)
