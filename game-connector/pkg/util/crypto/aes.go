// Package crypto holds the vendor-independent algorithms. Keys are always parameters,
// never config, so "same algorithm, different key" is just a different call.
package crypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"errors"
)

var ErrPadding = errors.New("crypto: invalid PKCS7 padding")

func newBlock(key, iv []byte) (cipher.Block, error) {
	b, err := aes.NewCipher(key) // key must be 16, 24 or 32 bytes
	if err != nil {
		return nil, err
	}
	if len(iv) != b.BlockSize() { // cipher.NewCBC* panics on a wrong IV length
		return nil, errors.New("crypto: iv must be 16 bytes")
	}
	return b, nil
}

// AESCBCEncrypt encrypts plain with AES-CBC and PKCS7 padding.
func AESCBCEncrypt(plain, key, iv []byte) ([]byte, error) {
	b, err := newBlock(key, iv)
	if err != nil {
		return nil, err
	}
	pad := b.BlockSize() - len(plain)%b.BlockSize()
	padded := append(append([]byte{}, plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(b, iv).CryptBlocks(out, padded)
	return out, nil
}

// AESCBCDecrypt reverses AESCBCEncrypt. Bad input returns an error instead of panicking.
func AESCBCDecrypt(ct, key, iv []byte) ([]byte, error) {
	b, err := newBlock(key, iv)
	if err != nil {
		return nil, err
	}
	if len(ct) == 0 || len(ct)%b.BlockSize() != 0 {
		return nil, errors.New("crypto: ciphertext is not a multiple of the block size")
	}
	out := make([]byte, len(ct))
	cipher.NewCBCDecrypter(b, iv).CryptBlocks(out, ct)
	pad := int(out[len(out)-1])
	if pad == 0 || pad > b.BlockSize() || pad > len(out) {
		return nil, ErrPadding
	}
	for _, c := range out[len(out)-pad:] {
		if int(c) != pad {
			return nil, ErrPadding
		}
	}
	return out[:len(out)-pad], nil
}
