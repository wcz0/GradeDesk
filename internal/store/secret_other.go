//go:build !windows && !darwin && !linux

package store

func platformSecretBackend() SecretBackend {
	return unsupportedSecretBackend{}
}

type unsupportedSecretBackend struct{}

func (unsupportedSecretBackend) Save(string, []byte, *SecretMeta, func(SecretMeta) error) error {
	return errSecretUnsupported
}

func (unsupportedSecretBackend) Load(string, SecretMeta) ([]byte, error) {
	return nil, errSecretUnsupported
}

func (unsupportedSecretBackend) Clear(string, *SecretMeta, func(SecretMeta) error) (string, error) {
	return "", errSecretUnsupported
}
