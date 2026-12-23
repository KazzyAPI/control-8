// Package slug holds the one rule for the names of products, apps, environments, namespaces and targets.
package slug

import "regexp"

var valid = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)

// Valid reports 1 to 32 lowercase letters, digits and hyphens that start and end with a letter or digit.
func Valid(s string) bool { return valid.MatchString(s) }
