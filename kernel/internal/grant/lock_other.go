//go:build !unix

package grant

func lockFile(string) (func(), error) {
	return func() {}, nil
}
