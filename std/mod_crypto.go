package std

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"math/big"
	"strings"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var cryptoExports = []string{
	"sha256",
	"sha512",
	"sha1",
	"md5",
	"hash",
	"hashBytes",
	"hmacSha256",
	"hmacSha512",
	"hmacBytes",
	"pbkdf2Sha256",
	"timingSafeEqual",
	"randomBytes",
	"randomInt",
	"randomFloat",
	"randomHex",
	"randomUUID",
}

func newHashByName(algo string) (func() hash.Hash, bool) {
	switch strings.ToLower(algo) {
	case "sha256", "sha-256":
		return sha256.New, true
	case "sha512", "sha-512":
		return sha512.New, true
	case "sha1", "sha-1":
		return sha1.New, true
	case "md5":
		return md5.New, true
	default:
		return nil, false
	}
}

func computeDigest(algo string, data []byte) ([]byte, bool) {
	ctor, ok := newHashByName(algo)
	if !ok {
		return nil, false
	}
	h := ctor()
	h.Write(data)
	return h.Sum(nil), true
}

func buildCryptoModule(_ *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		hexHashFn := func(name, algo string) coldmoon.Value {
			return fnVal(realm, name, 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				data, errCo, ok := requireBytesOrString(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				sum, _ := computeDigest(algo, data)
				return coldmoon.NewStringValue(hex.EncodeToString(sum))
			})
		}
		hmacHexFn := func(name, algo string) coldmoon.Value {
			return fnVal(realm, name, 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				key, errCo, ok := requireBytesOrString(realm, args, 0, "key")
				if !ok {
					return errCo
				}
				data, errCo, ok := requireBytesOrString(realm, args, 1, "data")
				if !ok {
					return errCo
				}
				ctor, _ := newHashByName(algo)
				mac := hmac.New(ctor, key)
				mac.Write(data)
				return coldmoon.NewStringValue(hex.EncodeToString(mac.Sum(nil)))
			})
		}

		return map[string]coldmoon.Value{
			"sha256": hexHashFn("sha256", "sha256"),
			"sha512": hexHashFn("sha512", "sha512"),
			"sha1":   hexHashFn("sha1", "sha1"),
			"md5":    hexHashFn("md5", "md5"),
			"hash": fnVal(realm, "hash", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				algo, errCo, ok := requireString(realm, args, 0, "algorithm")
				if !ok {
					return errCo
				}
				data, errCo, ok := requireBytesOrString(realm, args, 1, "data")
				if !ok {
					return errCo
				}
				sum, ok := computeDigest(algo, data)
				if !ok {
					return throwRangeError(realm, fmt.Sprintf("unsupported hash algorithm %q", algo))
				}
				return coldmoon.NewStringValue(hex.EncodeToString(sum))
			}),
			"hashBytes": fnVal(realm, "hashBytes", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				algo, errCo, ok := requireString(realm, args, 0, "algorithm")
				if !ok {
					return errCo
				}
				data, errCo, ok := requireBytesOrString(realm, args, 1, "data")
				if !ok {
					return errCo
				}
				sum, ok := computeDigest(algo, data)
				if !ok {
					return throwRangeError(realm, fmt.Sprintf("unsupported hash algorithm %q", algo))
				}
				return newUint8Array(realm, sum)
			}),
			"hmacSha256": hmacHexFn("hmacSha256", "sha256"),
			"hmacSha512": hmacHexFn("hmacSha512", "sha512"),
			"hmacBytes": fnVal(realm, "hmacBytes", 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				algo, errCo, ok := requireString(realm, args, 0, "algorithm")
				if !ok {
					return errCo
				}
				key, errCo, ok := requireBytesOrString(realm, args, 1, "key")
				if !ok {
					return errCo
				}
				data, errCo, ok := requireBytesOrString(realm, args, 2, "data")
				if !ok {
					return errCo
				}
				ctor, ok := newHashByName(algo)
				if !ok {
					return throwRangeError(realm, fmt.Sprintf("unsupported hash algorithm %q", algo))
				}
				mac := hmac.New(ctor, key)
				mac.Write(data)
				return newUint8Array(realm, mac.Sum(nil))
			}),
			"pbkdf2Sha256": fnVal(realm, "pbkdf2Sha256", 4, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				password, errCo, ok := requireString(realm, args, 0, "password")
				if !ok {
					return errCo
				}
				salt, errCo, ok := requireBytesOrString(realm, args, 1, "salt")
				if !ok {
					return errCo
				}
				iter, errCo, ok := requireInt(realm, args, 2, "iterations")
				if !ok {
					return errCo
				}
				keyLen, errCo, ok := requireInt(realm, args, 3, "keyLength")
				if !ok {
					return errCo
				}
				if iter < 1 {
					return throwRangeError(realm, "iterations must be >= 1")
				}
				if keyLen < 1 {
					return throwRangeError(realm, "keyLength must be >= 1")
				}
				dk, err := pbkdf2.Key(sha256.New, password, salt, iter, keyLen)
				if err != nil {
					return throwError(realm, err.Error())
				}
				return newUint8Array(realm, dk)
			}),
			"timingSafeEqual": fnVal(realm, "timingSafeEqual", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				a, errCo, ok := requireBytesOrString(realm, args, 0, "a")
				if !ok {
					return errCo
				}
				b, errCo, ok := requireBytesOrString(realm, args, 1, "b")
				if !ok {
					return errCo
				}
				if subtle.ConstantTimeCompare(a, b) == 1 {
					return coldmoon.TrueValue
				}
				return coldmoon.FalseValue
			}),
			"randomBytes": fnVal(realm, "randomBytes", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				n, errCo, ok := requireInt(realm, args, 0, "length")
				if !ok {
					return errCo
				}
				if n < 0 {
					return throwRangeError(realm, "length must be non-negative")
				}
				buf := make([]byte, n)
				if _, err := rand.Read(buf); err != nil {
					return throwError(realm, err.Error())
				}
				return newUint8Array(realm, buf)
			}),
			"randomInt": fnVal(realm, "randomInt", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				minVal, errCo, ok := requireInt(realm, args, 0, "min")
				if !ok {
					return errCo
				}
				maxVal, errCo, ok := requireInt(realm, args, 1, "max")
				if !ok {
					return errCo
				}
				if maxVal <= minVal {
					return throwRangeError(realm, "max must be greater than min")
				}
				span := big.NewInt(int64(maxVal - minVal))
				n, err := rand.Int(rand.Reader, span)
				if err != nil {
					return throwError(realm, err.Error())
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(minVal + int(n.Int64())))
			}),
			"randomFloat": fnVal(realm, "randomFloat", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				var b [8]byte
				if _, err := rand.Read(b[:]); err != nil {
					return throwError(realm, err.Error())
				}
				// Use top 53 bits for a uniform float64 in [0, 1).
				u := binary.BigEndian.Uint64(b[:]) >> 11
				return coldmoon.NewNumberValue(coldmoon.JSNumber(float64(u) / (1 << 53)))
			}),
			"randomHex": fnVal(realm, "randomHex", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				byteLen, errCo, ok := requireInt(realm, args, 0, "byteLength")
				if !ok {
					return errCo
				}
				if byteLen < 0 {
					return throwRangeError(realm, "byteLength must be non-negative")
				}
				buf := make([]byte, byteLen)
				if _, err := rand.Read(buf); err != nil {
					return throwError(realm, err.Error())
				}
				return coldmoon.NewStringValue(hex.EncodeToString(buf))
			}),
			"randomUUID": fnVal(realm, "randomUUID", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				var uuid [16]byte
				if _, err := rand.Read(uuid[:]); err != nil {
					return throwError(realm, err.Error())
				}
				uuid[6] = (uuid[6] & 0x0f) | 0x40 // version 4
				uuid[8] = (uuid[8] & 0x3f) | 0x80 // RFC 4122 variant
				return coldmoon.NewStringValue(fmt.Sprintf(
					"%x-%x-%x-%x-%x",
					uuid[0:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:16],
				))
			}),
		}, coldmoon.CompletionValue{}
	}
}
