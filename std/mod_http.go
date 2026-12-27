package std

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var httpExports = []string{
	"STATUS",
	"statusText",
	"request",
	"get",
	"post",
	"put",
	"patch",
	"del",
	"head",
	"serve",
}

type httpResponseData struct {
	status     int
	statusText string
	url        string
	headers    map[string]string
	body       []byte
}

func makeHTTPStatusObject(realm *coldmoon.Realm) coldmoon.Value {
	obj := newPlainObject(realm)
	statuses := map[string]int{
		"OK":                    http.StatusOK,
		"CREATED":               http.StatusCreated,
		"ACCEPTED":              http.StatusAccepted,
		"NO_CONTENT":            http.StatusNoContent,
		"MOVED_PERMANENTLY":     http.StatusMovedPermanently,
		"FOUND":                 http.StatusFound,
		"NOT_MODIFIED":          http.StatusNotModified,
		"BAD_REQUEST":           http.StatusBadRequest,
		"UNAUTHORIZED":          http.StatusUnauthorized,
		"FORBIDDEN":             http.StatusForbidden,
		"NOT_FOUND":             http.StatusNotFound,
		"METHOD_NOT_ALLOWED":    http.StatusMethodNotAllowed,
		"CONFLICT":              http.StatusConflict,
		"INTERNAL_SERVER_ERROR": http.StatusInternalServerError,
		"NOT_IMPLEMENTED":       http.StatusNotImplemented,
		"BAD_GATEWAY":           http.StatusBadGateway,
		"SERVICE_UNAVAILABLE":   http.StatusServiceUnavailable,
	}
	for k, v := range statuses {
		setReadonlyProp(obj, k, coldmoon.NewNumberValue(coldmoon.JSNumber(v)))
	}
	return obj.ToValue()
}

func headersToObject(realm *coldmoon.Realm, headers map[string]string) coldmoon.Value {
	obj := newPlainObject(realm)
	for k, v := range headers {
		setProp(obj, k, coldmoon.NewStringValue(v))
	}
	return obj.ToValue()
}

func responseDataToValue(realm *coldmoon.Realm, data httpResponseData) coldmoon.Value {
	obj := newPlainObject(realm)
	setProp(obj, "status", coldmoon.NewNumberValue(coldmoon.JSNumber(data.status)))
	setProp(obj, "statusText", coldmoon.NewStringValue(data.statusText))
	if data.status >= 200 && data.status < 300 {
		setProp(obj, "ok", coldmoon.TrueValue)
	} else {
		setProp(obj, "ok", coldmoon.FalseValue)
	}
	setProp(obj, "url", coldmoon.NewStringValue(data.url))
	setProp(obj, "headers", headersToObject(realm, data.headers))
	setProp(obj, "bodyBytes", newUint8Array(realm, data.body))
	bodyText := string(data.body)
	setMethod(realm, obj, "text", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
		return coldmoon.NewStringValue(bodyText)
	})
	setMethod(realm, obj, "json", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
		var parsed any
		if err := json.Unmarshal(data.body, &parsed); err != nil {
			return throwError(realm, "invalid JSON response: "+err.Error())
		}
		return goJSONToValue(realm, parsed)
	})
	setMethod(realm, obj, "header", 1, func(_ coldmoon.Value, hArgs []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
		name, errCo, ok := requireString(realm, hArgs, 0, "name")
		if !ok {
			return errCo
		}
		if v, exists := data.headers[strings.ToLower(name)]; exists {
			return coldmoon.NewStringValue(v)
		}
		return coldmoon.UndefinedValue
	})
	return obj.ToValue()
}

func performHTTPRequest(
	realm *coldmoon.Realm,
	ctx *Context,
	method string,
	rawURL string,
	opts coldmoon.ObjectType,
	bodyArg coldmoon.Value,
) (coldmoon.Value, bool) {
	headers := make(map[string]string)
	var body []byte
	timeoutMs := 0.0

	if opts != nil {
		if m, has := getOptString(opts, "method"); has && m != "" {
			method = strings.ToUpper(m)
		}
		if t, has := getOptNumber(opts, "timeoutMs"); has && t > 0 {
			timeoutMs = t
		}
		hPK := coldmoon.NewStringPropertyKey("headers")
		if opts.HasProperty(hPK) && !isNullish(opts.Get(hPK)) {
			if hObj, ok := getOptObj(opts.Get(hPK)); ok {
				for _, key := range coldmoon.InternalOwnPropertyKeys(hObj) {
					sk, ok := key.(coldmoon.StringPropertyKey)
					if !ok {
						continue
					}
					desc := coldmoon.OrdinaryGetOwnProperty(hObj, key)
					if desc == nil || !desc.Enumerable {
						continue
					}
					val := hObj.Get(sk)
					if !isNullish(val) {
						headers[sk.Value] = formatValue(val)
					}
				}
			}
		}
		if bodyArg == nil {
			bPK := coldmoon.NewStringPropertyKey("body")
			if opts.HasProperty(bPK) {
				bodyArg = opts.Get(bPK)
			}
		}
		jPK := coldmoon.NewStringPropertyKey("json")
		if bodyArg == nil && opts.HasProperty(jPK) && !isNullish(opts.Get(jPK)) {
			gv, ok := valueToGoJSON(realm, opts.Get(jPK))
			if !ok {
				return throwTypeError(realm, "options.json is not JSON serializable").Error(), false
			}
			encoded, err := json.Marshal(gv)
			if err != nil {
				return throwError(realm, err.Error()).Error(), false
			}
			body = encoded
			if _, hasCT := findHeaderCI(headers, "content-type"); !hasCT {
				headers["Content-Type"] = "application/json"
			}
		}
	}

	if bodyArg != nil && !isNullish(bodyArg) && body == nil {
		switch v := bodyArg.(type) {
		case *coldmoon.StringValue:
			body = []byte(v.Data)
		default:
			if b, ok := coldmoon.BytesFromValue(bodyArg); ok {
				body = b
			} else if bodyArg.IsObject() {
				gv, ok := valueToGoJSON(realm, bodyArg)
				if !ok {
					return throwTypeError(realm, "request body is not serializable").Error(), false
				}
				encoded, err := json.Marshal(gv)
				if err != nil {
					return throwError(realm, err.Error()).Error(), false
				}
				body = encoded
				if _, hasCT := findHeaderCI(headers, "content-type"); !hasCT {
					headers["Content-Type"] = "application/json"
				}
			} else {
				body = []byte(formatValue(bodyArg))
			}
		}
	}

	client := ctx.httpClient
	if method == "" {
		method = http.MethodGet
	}

	promise := makeAsyncPromise(realm, func() (any, error) {
		reqCtx := context.Background()
		var cancel context.CancelFunc
		if timeoutMs > 0 {
			reqCtx, cancel = context.WithTimeout(reqCtx, time.Duration(timeoutMs*float64(time.Millisecond)))
			defer cancel()
		}
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(reqCtx, method, rawURL, reader)
		if err != nil {
			return nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		respBody, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		respHeaders := make(map[string]string, len(resp.Header))
		for k, vs := range resp.Header {
			respHeaders[strings.ToLower(k)] = strings.Join(vs, ", ")
		}
		finalURL := rawURL
		if resp.Request != nil && resp.Request.URL != nil {
			finalURL = resp.Request.URL.String()
		}
		return httpResponseData{
			status:     resp.StatusCode,
			statusText: http.StatusText(resp.StatusCode),
			url:        finalURL,
			headers:    respHeaders,
			body:       respBody,
		}, nil
	}, func(r *coldmoon.Realm, res any, err error) (coldmoon.Value, coldmoon.Value) {
		if err != nil {
			return nil, newCodedError(r, "HTTPError", "EHTTP", err.Error(), nil)
		}
		return responseDataToValue(r, res.(httpResponseData)), nil
	})
	return promise, true
}

func findHeaderCI(headers map[string]string, target string) (string, bool) {
	lower := strings.ToLower(target)
	for k, v := range headers {
		if strings.ToLower(k) == lower {
			return v, true
		}
	}
	return "", false
}

type serverReply struct {
	status  int
	headers map[string]string
	body    []byte
}

func extractServerReply(realm *coldmoon.Realm, val coldmoon.Value) serverReply {
	if isNullish(val) {
		return serverReply{status: http.StatusNoContent}
	}
	if s, ok := val.(*coldmoon.StringValue); ok {
		return serverReply{
			status:  http.StatusOK,
			headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"},
			body:    []byte(s.Data),
		}
	}
	if b, ok := coldmoon.BytesFromValue(val); ok {
		return serverReply{
			status:  http.StatusOK,
			headers: map[string]string{"Content-Type": "application/octet-stream"},
			body:    b,
		}
	}
	obj, ok := val.GetObject()
	if !ok {
		return serverReply{
			status:  http.StatusOK,
			headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"},
			body:    []byte(formatValue(val)),
		}
	}
	status := http.StatusOK
	if n, has := getOptNumber(obj, "status"); has {
		status = int(n)
	}
	headers := make(map[string]string)
	hPK := coldmoon.NewStringPropertyKey("headers")
	if obj.HasProperty(hPK) && !isNullish(obj.Get(hPK)) {
		if hObj, ok := getOptObj(obj.Get(hPK)); ok {
			for _, key := range coldmoon.InternalOwnPropertyKeys(hObj) {
				sk, ok := key.(coldmoon.StringPropertyKey)
				if !ok {
					continue
				}
				desc := coldmoon.OrdinaryGetOwnProperty(hObj, key)
				if desc == nil || !desc.Enumerable {
					continue
				}
				hv := hObj.Get(sk)
				if !isNullish(hv) {
					headers[sk.Value] = formatValue(hv)
				}
			}
		}
	}
	var body []byte
	if obj.HasProperty(coldmoon.NewStringPropertyKey("json")) {
		jv := obj.Get(coldmoon.NewStringPropertyKey("json"))
		if !isNullish(jv) {
			if gv, ok := valueToGoJSON(realm, jv); ok {
				if encoded, err := json.Marshal(gv); err == nil {
					body = encoded
					if _, hasCT := findHeaderCI(headers, "content-type"); !hasCT {
						headers["Content-Type"] = "application/json"
					}
				}
			}
		}
	}
	if body == nil && obj.HasProperty(coldmoon.NewStringPropertyKey("body")) {
		bv := obj.Get(coldmoon.NewStringPropertyKey("body"))
		if !isNullish(bv) {
			if s, ok := bv.(*coldmoon.StringValue); ok {
				body = []byte(s.Data)
			} else if b, ok := coldmoon.BytesFromValue(bv); ok {
				body = b
			} else {
				body = []byte(formatValue(bv))
			}
		}
	}
	return serverReply{status: status, headers: headers, body: body}
}

func buildHTTPModule(ctx *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		bodyMethodFn := func(name, method string) coldmoon.Value {
			return fnVal(realm, name, 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawURL, errCo, ok := requireString(realm, args, 0, "url")
				if !ok {
					return errCo
				}
				bodyArg := argAt(args, 1)
				if bodyArg == coldmoon.UndefinedValue {
					bodyArg = nil
				}
				opts, _ := getOptObj(argAt(args, 2))
				res, ok := performHTTPRequest(realm, ctx, method, rawURL, opts, bodyArg)
				if !ok {
					return coldmoon.ThrowCompletion(res)
				}
				return res
			})
		}
		noBodyMethodFn := func(name, method string) coldmoon.Value {
			return fnVal(realm, name, 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawURL, errCo, ok := requireString(realm, args, 0, "url")
				if !ok {
					return errCo
				}
				opts, _ := getOptObj(argAt(args, 1))
				res, ok := performHTTPRequest(realm, ctx, method, rawURL, opts, nil)
				if !ok {
					return coldmoon.ThrowCompletion(res)
				}
				return res
			})
		}

		return map[string]coldmoon.Value{
			"STATUS": makeHTTPStatusObject(realm),
			"statusText": fnVal(realm, "statusText", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				code, errCo, ok := requireInt(realm, args, 0, "code")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(http.StatusText(code))
			}),
			"request": fnVal(realm, "request", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawURL, errCo, ok := requireString(realm, args, 0, "url")
				if !ok {
					return errCo
				}
				opts, _ := getOptObj(argAt(args, 1))
				res, ok := performHTTPRequest(realm, ctx, http.MethodGet, rawURL, opts, nil)
				if !ok {
					return coldmoon.ThrowCompletion(res)
				}
				return res
			}),
			"get":   noBodyMethodFn("get", http.MethodGet),
			"head":  noBodyMethodFn("head", http.MethodHead),
			"del":   noBodyMethodFn("del", http.MethodDelete),
			"post":  bodyMethodFn("post", http.MethodPost),
			"put":   bodyMethodFn("put", http.MethodPut),
			"patch": bodyMethodFn("patch", http.MethodPatch),
			"serve": fnVal(realm, "serve", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				opts, ok := getOptObj(argAt(args, 0))
				if !ok {
					return throwTypeError(realm, "serve options must be an object")
				}
				handlerVal := argAt(args, 1)
				if !coldmoon.IsCallable(handlerVal) {
					return throwTypeError(realm, "serve handler must be a function")
				}
				handlerObj := coldmoon.MustGetObject(handlerVal)

				host := "127.0.0.1"
				if h, has := getOptString(opts, "host"); has && h != "" {
					host = h
				}
				port := 0
				if p, has := getOptNumber(opts, "port"); has {
					port = int(p)
				}
				addr := net.JoinHostPort(host, strconv.Itoa(port))
				listener, err := net.Listen("tcp", addr)
				if err != nil {
					return throwCodedError(realm, "HTTPError", "ELISTEN", err.Error(), nil)
				}
				tcpAddr := listener.Addr().(*net.TCPAddr)
				boundAddr := listener.Addr().String()
				boundPort := tcpAddr.Port
				serverURL := fmt.Sprintf("http://%s", boundAddr)

				mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					reqBody, err := io.ReadAll(r.Body)
					_ = r.Body.Close()
					if err != nil {
						http.Error(w, "failed to read request body", http.StatusBadRequest)
						return
					}
					reqHeaders := make(map[string]string, len(r.Header))
					for k, vs := range r.Header {
						reqHeaders[strings.ToLower(k)] = strings.Join(vs, ", ")
					}
					reqQuery := make(map[string]string)
					for k, vs := range r.URL.Query() {
						if len(vs) > 0 {
							reqQuery[k] = vs[0]
						}
					}
					method := r.Method
					path := r.URL.Path
					rawURL := r.URL.String()

					replyCh := make(chan serverReply, 1)
					sendReply := func(rep serverReply) {
						select {
						case replyCh <- rep:
						default:
						}
					}

					realm.Agent.Scheduler.EnqueuePromiseJob(&coldmoon.Job{
						Fun: func(any) coldmoon.Value {
							reqObj := newPlainObject(realm)
							setProp(reqObj, "method", coldmoon.NewStringValue(method))
							setProp(reqObj, "url", coldmoon.NewStringValue(rawURL))
							setProp(reqObj, "path", coldmoon.NewStringValue(path))
							setProp(reqObj, "headers", headersToObject(realm, reqHeaders))
							qObj := newPlainObject(realm)
							for k, v := range reqQuery {
								setProp(qObj, k, coldmoon.NewStringValue(v))
							}
							setProp(reqObj, "query", qObj.ToValue())
							setProp(reqObj, "body", coldmoon.NewStringValue(string(reqBody)))
							setProp(reqObj, "bodyBytes", newUint8Array(realm, reqBody))
							setMethod(realm, reqObj, "text", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
								return coldmoon.NewStringValue(string(reqBody))
							})
							setMethod(realm, reqObj, "json", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
								var parsed any
								if err := json.Unmarshal(reqBody, &parsed); err != nil {
									return throwError(realm, "invalid JSON request body: "+err.Error())
								}
								return goJSONToValue(realm, parsed)
							})

							callRes := handlerObj.Call(coldmoon.UndefinedValue, []coldmoon.Value{reqObj.ToValue()})
							if callRes.IsAbrupt() {
								msg := "internal server error"
								if callRes.Error() != nil {
									msg = formatValue(callRes.Error())
								}
								sendReply(serverReply{
									status:  http.StatusInternalServerError,
									headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"},
									body:    []byte(msg),
								})
								return coldmoon.UndefinedValue
							}
							retVal := callRes.Data()
							if retVal != nil && retVal.IsPromise() {
								pObj := coldmoon.MustGetObject(retVal)
								onOK := coldmoon.NewBuiltinFunction(realm, "", 1, func(_ coldmoon.Value, cbArgs []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
									sendReply(extractServerReply(realm, argAt(cbArgs, 0)))
									return coldmoon.UndefinedValue
								})
								onErr := coldmoon.NewBuiltinFunction(realm, "", 1, func(_ coldmoon.Value, cbArgs []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
									msg := formatValue(argAt(cbArgs, 0))
									sendReply(serverReply{
										status:  http.StatusInternalServerError,
										headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"},
										body:    []byte(msg),
									})
									return coldmoon.UndefinedValue
								})
								coldmoon.PerformPromiseThen(realm.Agent, pObj, onOK.ToValue(), onErr.ToValue(), nil)
								return coldmoon.UndefinedValue
							}
							sendReply(extractServerReply(realm, retVal))
							return coldmoon.UndefinedValue
						},
					}, realm)

					select {
					case rep := <-replyCh:
						for k, v := range rep.headers {
							w.Header().Set(k, v)
						}
						if rep.status == 0 {
							rep.status = http.StatusOK
						}
						w.WriteHeader(rep.status)
						if len(rep.body) > 0 {
							_, _ = w.Write(rep.body)
						}
					case <-r.Context().Done():
						return
					}
				})

				srv := &http.Server{Handler: mux}
				realm.Agent.Scheduler.StartTask(func() {
					_ = srv.Serve(listener)
				})

				var closeOnce sync.Once
				closeFn := func() {
					closeOnce.Do(func() {
						_ = srv.Close()
						_ = listener.Close()
					})
				}

				serverObj := newPlainObject(realm)
				setReadonlyProp(serverObj, "addr", coldmoon.NewStringValue(boundAddr))
				setReadonlyProp(serverObj, "host", coldmoon.NewStringValue(host))
				setReadonlyProp(serverObj, "port", coldmoon.NewNumberValue(coldmoon.JSNumber(boundPort)))
				setReadonlyProp(serverObj, "url", coldmoon.NewStringValue(serverURL))
				setMethod(realm, serverObj, "close", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
					closeFn()
					return coldmoon.UndefinedValue
				})
				return serverObj.ToValue()
			}),
		}, coldmoon.CompletionValue{}
	}
}
