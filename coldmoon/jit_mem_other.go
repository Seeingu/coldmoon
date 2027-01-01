//go:build !((darwin || linux) && arm64 && !race)

package coldmoon

// NewDefaultJITBackend returns the pure-Go PortableJITBackend on platforms or
// build modes (such as -race) without a native machine-code backend.
func NewDefaultJITBackend() JITBackend {
	return NewPortableJITBackend()
}
