// Package trace_depend provides basic package structure.
package trace_depend

// Dummy struct.
type Dummy struct {
	Path string
}

// NewDummy instantiates Dummy struct.
func NewDummy(path string) *Dummy {
	return &Dummy{
		Path: path,
	}
}
