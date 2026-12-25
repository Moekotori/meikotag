//go:build !windows && !linux && !darwin

package filemove

func renameExclusive(string, string) (error, bool) { return nil, false }
