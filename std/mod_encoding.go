package std

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var encodingExports = []string{
	"base64Encode",
	"base64Decode",
	"base64UrlEncode",
	"base64UrlDecode",
	"hexEncode",
	"hexDecode",
	"utf8Encode",
	"utf8Decode",
	"jsonParse",
	"jsonStringify",
	"jsonPretty",
}

func buildEncodingModule(_ *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		return map[string]coldmoon.Value{
			"base64Encode": fnVal(realm, "base64Encode", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				b, errCo, ok := requireBytesOrString(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(base64.StdEncoding.EncodeToString(b))
			}),
			"base64Decode": fnVal(realm, "base64Decode", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				b, err := base64.StdEncoding.DecodeString(s)
				if err != nil {
					return throwError(realm, "invalid base64: "+err.Error())
				}
				return newUint8Array(realm, b)
			}),
			"base64UrlEncode": fnVal(realm, "base64UrlEncode", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				b, errCo, ok := requireBytesOrString(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(base64.RawURLEncoding.EncodeToString(b))
			}),
			"base64UrlDecode": fnVal(realm, "base64UrlDecode", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				b, err := base64.RawURLEncoding.DecodeString(s)
				if err != nil {
					b, err = base64.URLEncoding.DecodeString(s)
				}
				if err != nil {
					return throwError(realm, "invalid base64url: "+err.Error())
				}
				return newUint8Array(realm, b)
			}),
			"hexEncode": fnVal(realm, "hexEncode", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				b, errCo, ok := requireBytesOrString(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(hex.EncodeToString(b))
			}),
			"hexDecode": fnVal(realm, "hexDecode", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				b, err := hex.DecodeString(s)
				if err != nil {
					return throwError(realm, "invalid hex: "+err.Error())
				}
				return newUint8Array(realm, b)
			}),
			"utf8Encode": fnVal(realm, "utf8Encode", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				return newUint8Array(realm, []byte(s))
			}),
			"utf8Decode": fnVal(realm, "utf8Decode", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				b, errCo, ok := requireBytes(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(string(b))
			}),
			"jsonParse": fnVal(realm, "jsonParse", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				var parsed any
				if err := json.Unmarshal([]byte(s), &parsed); err != nil {
					return throwError(realm, "invalid JSON: "+err.Error())
				}
				return goJSONToValue(realm, parsed)
			}),
			"jsonStringify": fnVal(realm, "jsonStringify", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				gv, ok := valueToGoJSON(realm, argAt(args, 0))
				if !ok {
					return throwTypeError(realm, "value is not JSON serializable")
				}
				var buf bytes.Buffer
				enc := json.NewEncoder(&buf)
				enc.SetEscapeHTML(false)
				if err := enc.Encode(gv); err != nil {
					return throwError(realm, err.Error())
				}
				out := buf.Bytes()
				if len(out) > 0 && out[len(out)-1] == '\n' {
					out = out[:len(out)-1]
				}
				return coldmoon.NewStringValue(string(out))
			}),
			"jsonPretty": fnVal(realm, "jsonPretty", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				gv, ok := valueToGoJSON(realm, argAt(args, 0))
				if !ok {
					return throwTypeError(realm, "value is not JSON serializable")
				}
				indent, errCo, ok := optString(realm, args, 1, "  ", "indent")
				if !ok {
					return errCo
				}
				var buf bytes.Buffer
				enc := json.NewEncoder(&buf)
				enc.SetEscapeHTML(false)
				enc.SetIndent("", indent)
				if err := enc.Encode(gv); err != nil {
					return throwError(realm, err.Error())
				}
				out := buf.Bytes()
				if len(out) > 0 && out[len(out)-1] == '\n' {
					out = out[:len(out)-1]
				}
				return coldmoon.NewStringValue(string(out))
			}),
		}, coldmoon.CompletionValue{}
	}
}
