//go:build !unix

package swarm

func lockFile(string) (func(), error) { return func() {}, nil }

func tryLockFile(string) (func(), bool, error) { return func() {}, true, nil }
