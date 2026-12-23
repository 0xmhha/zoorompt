//go:build !darwin

package osx

import "context"

type unsupportedKeychain struct{}

// NewDefaultKeychain returns an unsupported stub on non-macOS builds (D-08).
func NewDefaultKeychain() (Keychain, error) {
	return unsupportedKeychain{}, nil
}

func (unsupportedKeychain) Set(context.Context, string, string, []byte) error {
	return ErrUnsupportedPlatform
}
func (unsupportedKeychain) Get(context.Context, string, string) ([]byte, error) {
	return nil, ErrUnsupportedPlatform
}
func (unsupportedKeychain) Delete(context.Context, string, string) error {
	return ErrUnsupportedPlatform
}
func (unsupportedKeychain) Exists(context.Context, string, string) (bool, error) {
	return false, ErrUnsupportedPlatform
}
