package config

import (
	"github.com/muety/wakapi/lib"
)

type SharedDataKey string

const (
	MiddlewareKeyPrincipal   = SharedDataKey("principal")
	MiddlewareKeyPrincipalId = SharedDataKey("principal_identity")
)

type SharedData struct {
	*lib.ConcurrentMap[SharedDataKey, any]
}

func NewSharedData() *SharedData {
	return &SharedData{lib.NewConcurrentMap[SharedDataKey, any]()}
}
