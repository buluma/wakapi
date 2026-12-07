package utils

import (
	"slices"
	"strings"
)

func SplitMulti(s string, delimiters ...string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return slices.Contains(delimiters, string(r))
	})
}

func FindString(needle string, haystack []string, defaultVal string) string {
	for _, s := range haystack {
		if s == needle {
			return s
		}
	}
	return defaultVal
}
