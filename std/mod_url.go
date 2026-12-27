package std

import (
	"net/url"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var urlExports = []string{
	"parse",
	"format",
	"resolve",
	"joinPath",
	"parseQuery",
	"formatQuery",
	"encodeComponent",
	"decodeComponent",
	"isValid",
}

func parsedURLToObject(realm *coldmoon.Realm, u *url.URL) coldmoon.Value {
	obj := newPlainObject(realm)
	origin := ""
	if u.Scheme != "" && u.Host != "" {
		origin = u.Scheme + "://" + u.Host
	}
	search := ""
	if u.RawQuery != "" {
		search = "?" + u.RawQuery
	}
	hash := ""
	if u.Fragment != "" {
		hash = "#" + u.Fragment
	}
	username := ""
	password := ""
	if u.User != nil {
		username = u.User.Username()
		password, _ = u.User.Password()
	}
	queryObj := newPlainObject(realm)
	for k, vals := range u.Query() {
		if len(vals) > 0 {
			setProp(queryObj, k, coldmoon.NewStringValue(vals[0]))
		}
	}
	setProp(obj, "href", coldmoon.NewStringValue(u.String()))
	setProp(obj, "protocol", coldmoon.NewStringValue(u.Scheme))
	setProp(obj, "username", coldmoon.NewStringValue(username))
	setProp(obj, "password", coldmoon.NewStringValue(password))
	setProp(obj, "host", coldmoon.NewStringValue(u.Host))
	setProp(obj, "hostname", coldmoon.NewStringValue(u.Hostname()))
	setProp(obj, "port", coldmoon.NewStringValue(u.Port()))
	setProp(obj, "origin", coldmoon.NewStringValue(origin))
	setProp(obj, "pathname", coldmoon.NewStringValue(u.Path))
	setProp(obj, "search", coldmoon.NewStringValue(search))
	setProp(obj, "hash", coldmoon.NewStringValue(hash))
	setProp(obj, "query", queryObj.ToValue())
	return obj.ToValue()
}

func buildURLModule(_ *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		return map[string]coldmoon.Value{
			"parse": fnVal(realm, "parse", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				raw, errCo, ok := requireString(realm, args, 0, "input")
				if !ok {
					return errCo
				}
				u, err := url.Parse(raw)
				if err != nil {
					return throwError(realm, "invalid URL: "+err.Error())
				}
				return parsedURLToObject(realm, u)
			}),
			"format": fnVal(realm, "format", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				obj, ok := getOptObj(argAt(args, 0))
				if !ok {
					return throwTypeError(realm, "parts must be an object")
				}
				u := &url.URL{}
				if v, ok := getOptString(obj, "protocol"); ok {
					u.Scheme = v
				}
				if v, ok := getOptString(obj, "host"); ok && v != "" {
					u.Host = v
				} else if host, ok := getOptString(obj, "hostname"); ok && host != "" {
					if port, hasPort := getOptString(obj, "port"); hasPort && port != "" {
						u.Host = host + ":" + port
					} else {
						u.Host = host
					}
				}
				if user, ok := getOptString(obj, "username"); ok && user != "" {
					if pass, hasPass := getOptString(obj, "password"); hasPass && pass != "" {
						u.User = url.UserPassword(user, pass)
					} else {
						u.User = url.User(user)
					}
				}
				if p, ok := getOptString(obj, "pathname"); ok {
					u.Path = p
				}
				if s, ok := getOptString(obj, "search"); ok && s != "" {
					if len(s) > 0 && s[0] == '?' {
						s = s[1:]
					}
					u.RawQuery = s
				} else if qObj, ok := getOptObj(obj.Get(coldmoon.NewStringPropertyKey("query"))); ok {
					q := url.Values{}
					for _, key := range coldmoon.InternalOwnPropertyKeys(qObj) {
						if sk, ok := key.(coldmoon.StringPropertyKey); ok {
							desc := coldmoon.OrdinaryGetOwnProperty(qObj, key)
							if desc != nil && desc.Enumerable {
								v := qObj.Get(sk)
								if !isNullish(v) {
									q.Set(sk.Value, formatValue(v))
								}
							}
						}
					}
					u.RawQuery = q.Encode()
				}
				if h, ok := getOptString(obj, "hash"); ok && h != "" {
					if h[0] == '#' {
						h = h[1:]
					}
					u.Fragment = h
				}
				return coldmoon.NewStringValue(u.String())
			}),
			"resolve": fnVal(realm, "resolve", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				baseStr, errCo, ok := requireString(realm, args, 0, "base")
				if !ok {
					return errCo
				}
				refStr, errCo, ok := requireString(realm, args, 1, "ref")
				if !ok {
					return errCo
				}
				base, err := url.Parse(baseStr)
				if err != nil {
					return throwError(realm, "invalid base URL: "+err.Error())
				}
				ref, err := url.Parse(refStr)
				if err != nil {
					return throwError(realm, "invalid reference URL: "+err.Error())
				}
				return coldmoon.NewStringValue(base.ResolveReference(ref).String())
			}),
			"joinPath": fnVal(realm, "joinPath", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				baseStr, errCo, ok := requireString(realm, args, 0, "base")
				if !ok {
					return errCo
				}
				elems := make([]string, 0, max(0, len(args)-1))
				for i := 1; i < len(args); i++ {
					s, errCo, ok := requireString(realm, args, i, "segment")
					if !ok {
						return errCo
					}
					elems = append(elems, s)
				}
				joined, err := url.JoinPath(baseStr, elems...)
				if err != nil {
					return throwError(realm, err.Error())
				}
				return coldmoon.NewStringValue(joined)
			}),
			"parseQuery": fnVal(realm, "parseQuery", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				qs, errCo, ok := requireString(realm, args, 0, "query")
				if !ok {
					return errCo
				}
				if len(qs) > 0 && qs[0] == '?' {
					qs = qs[1:]
				}
				vals, err := url.ParseQuery(qs)
				if err != nil {
					return throwError(realm, "invalid query string: "+err.Error())
				}
				obj := newPlainObject(realm)
				for k, vs := range vals {
					setProp(obj, k, newStringArray(realm, vs))
				}
				return obj.ToValue()
			}),
			"formatQuery": fnVal(realm, "formatQuery", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				obj, ok := getOptObj(argAt(args, 0))
				if !ok {
					return throwTypeError(realm, "params must be an object")
				}
				q := url.Values{}
				for _, key := range coldmoon.InternalOwnPropertyKeys(obj) {
					sk, ok := key.(coldmoon.StringPropertyKey)
					if !ok {
						continue
					}
					desc := coldmoon.OrdinaryGetOwnProperty(obj, key)
					if desc == nil || !desc.Enumerable {
						continue
					}
					v := obj.Get(sk)
					if isNullish(v) {
						continue
					}
					if coldmoon.IsArray(v) {
						list, errCo, ok := toStringSlice(realm, v, sk.Value)
						if !ok {
							return errCo
						}
						for _, item := range list {
							q.Add(sk.Value, item)
						}
					} else {
						q.Set(sk.Value, formatValue(v))
					}
				}
				return coldmoon.NewStringValue(q.Encode())
			}),
			"encodeComponent": fnVal(realm, "encodeComponent", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "value")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(url.QueryEscape(s))
			}),
			"decodeComponent": fnVal(realm, "decodeComponent", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "value")
				if !ok {
					return errCo
				}
				decoded, err := url.QueryUnescape(s)
				if err != nil {
					return throwError(realm, "invalid query escape: "+err.Error())
				}
				return coldmoon.NewStringValue(decoded)
			}),
			"isValid": fnVal(realm, "isValid", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "input")
				if !ok {
					return errCo
				}
				u, err := url.Parse(s)
				if err != nil || u.Scheme == "" || u.Host == "" {
					return coldmoon.FalseValue
				}
				return coldmoon.TrueValue
			}),
		}, coldmoon.CompletionValue{}
	}
}
