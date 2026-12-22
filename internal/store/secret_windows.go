//go:build windows

package store

import (
	"encoding/base64"
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

const cryptProtectUIForbidden = 0x1

var (
	modCrypt32             = syscall.NewLazyDLL("crypt32.dll")
	modKernel32            = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtectData   = modCrypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = modCrypt32.NewProc("CryptUnprotectData")
	procLocalFree          = modKernel32.NewProc("LocalFree")
)

type dpapiBlob struct {
	cbData uint32
	pbData *byte
}

type dpapiSecretBackend struct{}

func platformSecretBackend() SecretBackend {
	return dpapiSecretBackend{}
}

func (dpapiSecretBackend) Save(_ string, plaintext []byte, meta *SecretMeta, persistMeta func(SecretMeta) error) error {
	if meta == nil {
		return errors.New("密钥元数据为空")
	}
	sealed, err := dpapiProtect(plaintext)
	if err != nil {
		return err
	}
	meta.DPAPI = base64.StdEncoding.EncodeToString(sealed)
	meta.KeychainAccount = ""
	meta.KeychainChunks = nil
	meta.KeychainClearPending = false
	meta.KeychainPendingCount = 0
	meta.KeychainPendingMaster = ""
	if persistMeta != nil {
		return persistMeta(*meta)
	}
	return nil
}

func (dpapiSecretBackend) Load(_ string, meta SecretMeta) ([]byte, error) {
	if meta.DPAPI == "" {
		return nil, errSecretNotFound
	}
	ciphertext, err := decodeStrictBase64(meta.DPAPI)
	if err != nil {
		return nil, fmt.Errorf("Windows DPAPI 密文格式无效: %w", err)
	}
	return dpapiUnprotect(ciphertext)
}

func (dpapiSecretBackend) Clear(_ string, meta *SecretMeta, persistMeta func(SecretMeta) error) (string, error) {
	if meta == nil {
		return "", errors.New("密钥元数据为空")
	}
	meta.DPAPI = ""
	if persistMeta != nil {
		return "", persistMeta(*meta)
	}
	return "", nil
}

func dpapiProtect(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	in := dpapiBlob{
		cbData: uint32(len(data)),
		pbData: &data[0],
	}
	var out dpapiBlob
	r1, _, callErr := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		return nil, fmt.Errorf("Windows 无法加密保存 API 密钥，请检查当前 Windows 账户状态: %w", callErr)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	copied := make([]byte, out.cbData)
	copy(copied, unsafe.Slice(out.pbData, out.cbData))
	return copied, nil
}

func dpapiUnprotect(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	in := dpapiBlob{
		cbData: uint32(len(data)),
		pbData: &data[0],
	}
	var out dpapiBlob
	r1, _, callErr := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		return nil, fmt.Errorf("Windows 无法解密本机 API 密钥，请在原 Windows 账户下重新保存: %w", callErr)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	copied := make([]byte, out.cbData)
	copy(copied, unsafe.Slice(out.pbData, out.cbData))
	return copied, nil
}
