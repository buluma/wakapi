package test

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/stretchr/testify/assert"
)

func AssertContainsHeaderMatching(t assert.TestingT, headers http.Header, headerName string, predicate func(string) bool, msgAndArgs ...any) bool {
	values := headers.Values(headerName)
	if len(values) == 0 {
		return assert.Fail(t, fmt.Sprintf("header %s not found in response", headerName), msgAndArgs...)
	}
	if slices.ContainsFunc(values, predicate) {
		return true
	}
	return assert.Fail(t, fmt.Sprintf("header matching predicate not found for %s", headerName), msgAndArgs...)
}
