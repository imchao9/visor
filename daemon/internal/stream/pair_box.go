package stream

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"fmt"
)

func pairPublic(value string) (*ecdh.PublicKey, error) {
	der, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, err
	}
	pub, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, err
	}
	ec, ok := pub.(*ecdsa.PublicKey)
	if !ok || ec.Curve.Params().Name != "P-256" {
		return nil, fmt.Errorf("expected P-256")
	}
	return ec.ECDH()
}
func pairBox(private *ecdh.PrivateKey, remote *ecdh.PublicKey, nonce string) (cipher.AEAD, error) {
	secret, err := private.ECDH(remote)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(wireKey(string(secret), "pair", []byte(nonce)))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
func sealPair(remote *ecdh.PublicKey, nonce string, data []byte) (string, error) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	box, err := pairBox(key, remote, nonce)
	if err != nil {
		return "", err
	}
	pub, err := x509.MarshalPKIXPublicKey(key.PublicKey())
	if err != nil {
		return "", err
	}
	iv := make([]byte, 12)
	rand.Read(iv)
	return base64.RawURLEncoding.EncodeToString(pub) + "." + base64.RawURLEncoding.EncodeToString(box.Seal(iv, iv, data, []byte(nonce))), nil
}
