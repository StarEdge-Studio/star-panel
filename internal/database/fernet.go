package database

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"time"
)

// fernetCipher implements standard Fernet (AES-128-CBC + PKCS7 + HMAC-SHA256)
// for 100% binary compatibility with Python's cryptography.fernet.Fernet.
type fernetCipher struct {
	signKey []byte // 16 bytes
	encKey  []byte // 16 bytes
}

func generateFernetKey() ([]byte, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	encoded := make([]byte, base64.URLEncoding.EncodedLen(len(raw)))
	base64.URLEncoding.Encode(encoded, raw)
	return encoded, nil
}

func newFernetCipher(encodedKey []byte) (*fernetCipher, error) {
	trimmed := bytes.TrimSpace(encodedKey)
	raw, err := base64.URLEncoding.DecodeString(string(trimmed))
	if err != nil {
		// Also accept unpadded base64url just in case
		raw, err = base64.RawURLEncoding.DecodeString(string(trimmed))
		if err != nil {
			return nil, err
		}
	}
	if len(raw) != 32 {
		return nil, errors.New("fernet key must be 32 bytes")
	}
	return &fernetCipher{
		signKey: raw[:16],
		encKey:  raw[16:],
	}, nil
}

func (f *fernetCipher) Encrypt(plaintext []byte) (string, error) {
	block, err := aes.NewCipher(f.encKey)
	if err != nil {
		return "", err
	}
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}

	padded := pkcs7Pad(plaintext, aes.BlockSize)
	ciphertext := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ciphertext, padded)

	// version (1) + timestamp (8) + iv (16) + ciphertext
	buf := make([]byte, 1+8+len(iv)+len(ciphertext)+sha256.Size)
	buf[0] = 0x80
	binary.BigEndian.PutUint64(buf[1:9], uint64(time.Now().Unix()))
	copy(buf[9:25], iv)
	copy(buf[25:25+len(ciphertext)], ciphertext)

	mac := hmac.New(sha256.New, f.signKey)
	mac.Write(buf[:25+len(ciphertext)])
	copy(buf[25+len(ciphertext):], mac.Sum(nil))

	return base64.URLEncoding.EncodeToString(buf), nil
}

func (f *fernetCipher) Decrypt(token string) ([]byte, error) {
	data, err := base64.URLEncoding.DecodeString(token)
	if err != nil {
		data, err = base64.RawURLEncoding.DecodeString(token)
		if err != nil {
			return nil, err
		}
	}
	if len(data) < 1+8+aes.BlockSize+aes.BlockSize+sha256.Size {
		return nil, errors.New("fernet token too short")
	}
	if data[0] != 0x80 {
		return nil, errors.New("unsupported fernet version")
	}

	payloadEnd := len(data) - sha256.Size
	payload := data[:payloadEnd]
	gotMAC := data[payloadEnd:]

	mac := hmac.New(sha256.New, f.signKey)
	mac.Write(payload)
	if !hmac.Equal(gotMAC, mac.Sum(nil)) {
		return nil, errors.New("invalid fernet signature")
	}

	iv := payload[9:25]
	ciphertext := payload[25:]
	if len(ciphertext)%aes.BlockSize != 0 {
		return nil, errors.New("invalid ciphertext block alignment")
	}

	block, err := aes.NewCipher(f.encKey)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, ciphertext)

	return pkcs7Unpad(plain, aes.BlockSize)
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	pad := blockSize - (len(data) % blockSize)
	out := make([]byte, len(data)+pad)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(pad)
	}
	return out
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, errors.New("invalid padded data")
	}
	pad := int(data[len(data)-1])
	if pad == 0 || pad > blockSize || pad > len(data) {
		return nil, errors.New("invalid pkcs7 padding")
	}
	for i := len(data) - pad; i < len(data); i++ {
		if int(data[i]) != pad {
			return nil, errors.New("invalid pkcs7 padding bytes")
		}
	}
	return data[:len(data)-pad], nil
}
