// Package collide holds a type whose name clashes with one in the openapi
// tests, so the tests can check that component names stay unique.
package collide

// Pet shares its name with the test package's Pet type.
type Pet struct {
	Tag string `json:"tag"`
}
