package std

import (
	"bytes"
	"encoding/csv"
	"strings"
	"unicode/utf8"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var csvExports = []string{
	"parse",
	"parseRecords",
	"stringify",
	"stringifyRecords",
}

func configureCSVReader(r *csv.Reader, opts coldmoon.ObjectType) error {
	r.FieldsPerRecord = -1
	if opts == nil {
		return nil
	}
	if delim, ok := getOptString(opts, "delimiter"); ok && delim != "" {
		rn, size := utf8.DecodeRuneInString(delim)
		if size != len(delim) {
			return errString("CSV delimiter must be a single Unicode character")
		}
		r.Comma = rn
	}
	if comment, ok := getOptString(opts, "comment"); ok && comment != "" {
		rn, size := utf8.DecodeRuneInString(comment)
		if size != len(comment) {
			return errString("CSV comment must be a single Unicode character")
		}
		r.Comment = rn
	}
	if trim, ok := getOptBool(opts, "trimLeadingSpace"); ok {
		r.TrimLeadingSpace = trim
	}
	return nil
}

type errString string

func (e errString) Error() string { return string(e) }

func configureCSVWriter(w *csv.Writer, opts coldmoon.ObjectType) error {
	if opts == nil {
		return nil
	}
	if delim, ok := getOptString(opts, "delimiter"); ok && delim != "" {
		rn, size := utf8.DecodeRuneInString(delim)
		if size != len(delim) {
			return errString("CSV delimiter must be a single Unicode character")
		}
		w.Comma = rn
	}
	if crlf, ok := getOptBool(opts, "crlf"); ok {
		w.UseCRLF = crlf
	}
	return nil
}

func buildCSVModule(_ *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		return map[string]coldmoon.Value{
			"parse": fnVal(realm, "parse", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				text, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				opts, _ := getOptObj(argAt(args, 1))
				r := csv.NewReader(strings.NewReader(text))
				if err := configureCSVReader(r, opts); err != nil {
					return throwRangeError(realm, err.Error())
				}
				rows, err := r.ReadAll()
				if err != nil {
					return throwError(realm, "CSV parse error: "+err.Error())
				}
				out := make([]coldmoon.Value, len(rows))
				for i, row := range rows {
					out[i] = newStringArray(realm, row)
				}
				return coldmoon.CreateArrayFromList(realm.Agent, out).ToValue()
			}),
			"parseRecords": fnVal(realm, "parseRecords", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				text, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				opts, _ := getOptObj(argAt(args, 1))
				r := csv.NewReader(strings.NewReader(text))
				if err := configureCSVReader(r, opts); err != nil {
					return throwRangeError(realm, err.Error())
				}
				rows, err := r.ReadAll()
				if err != nil {
					return throwError(realm, "CSV parse error: "+err.Error())
				}
				var headers []string
				startRow := 0
				if opts != nil {
					pk := coldmoon.NewStringPropertyKey("headers")
					if opts.HasProperty(pk) && !isNullish(opts.Get(pk)) {
						h, errCo, ok := toStringSlice(realm, opts.Get(pk), "headers")
						if !ok {
							return errCo
						}
						headers = h
					}
				}
				if headers == nil {
					if len(rows) == 0 {
						return coldmoon.CreateArrayFromList(realm.Agent, nil).ToValue()
					}
					headers = rows[0]
					startRow = 1
				}
				out := make([]coldmoon.Value, 0, len(rows)-startRow)
				for _, row := range rows[startRow:] {
					rec := newPlainObject(realm)
					for i, key := range headers {
						val := ""
						if i < len(row) {
							val = row[i]
						}
						setProp(rec, key, coldmoon.NewStringValue(val))
					}
					out = append(out, rec.ToValue())
				}
				return coldmoon.CreateArrayFromList(realm.Agent, out).ToValue()
			}),
			"stringify": fnVal(realm, "stringify", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rowsVal := argAt(args, 0)
				rowsObj, ok := rowsVal.GetObject()
				if !ok || !coldmoon.IsArray(rowsVal) {
					return throwTypeError(realm, "rows must be an array of string arrays")
				}
				opts, _ := getOptObj(argAt(args, 1))
				var buf bytes.Buffer
				w := csv.NewWriter(&buf)
				if err := configureCSVWriter(w, opts); err != nil {
					return throwRangeError(realm, err.Error())
				}
				lenCo := rowsObj.LengthOfArrayLike()
				if lenCo.IsAbrupt() {
					return coldmoon.CompletionFrom(coldmoon.CompletionValue{}, lenCo)
				}
				for i := 0; i < int(lenCo.Data()); i++ {
					rowVal := rowsObj.Get(coldmoon.NewIntegerIndexPropertyKey(coldmoon.JSInt(i)))
					row, errCo, ok := toStringSlice(realm, rowVal, "row")
					if !ok {
						return errCo
					}
					if err := w.Write(row); err != nil {
						return throwError(realm, err.Error())
					}
				}
				w.Flush()
				if err := w.Error(); err != nil {
					return throwError(realm, err.Error())
				}
				return coldmoon.NewStringValue(buf.String())
			}),
			"stringifyRecords": fnVal(realm, "stringifyRecords", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				recsVal := argAt(args, 0)
				recsObj, ok := recsVal.GetObject()
				if !ok || !coldmoon.IsArray(recsVal) {
					return throwTypeError(realm, "records must be an array of objects")
				}
				opts, _ := getOptObj(argAt(args, 1))
				var headers []string
				if opts != nil {
					pk := coldmoon.NewStringPropertyKey("headers")
					if opts.HasProperty(pk) && !isNullish(opts.Get(pk)) {
						h, errCo, ok := toStringSlice(realm, opts.Get(pk), "headers")
						if !ok {
							return errCo
						}
						headers = h
					}
				}
				lenCo := recsObj.LengthOfArrayLike()
				if lenCo.IsAbrupt() {
					return coldmoon.CompletionFrom(coldmoon.CompletionValue{}, lenCo)
				}
				n := int(lenCo.Data())
				if headers == nil && n > 0 {
					first := recsObj.Get(coldmoon.NewIntegerIndexPropertyKey(0))
					if fo, ok := first.GetObject(); ok {
						for _, key := range coldmoon.InternalOwnPropertyKeys(fo) {
							if sk, ok := key.(coldmoon.StringPropertyKey); ok {
								desc := coldmoon.OrdinaryGetOwnProperty(fo, key)
								if desc != nil && desc.Enumerable {
									headers = append(headers, sk.Value)
								}
							}
						}
					}
				}
				var buf bytes.Buffer
				w := csv.NewWriter(&buf)
				if err := configureCSVWriter(w, opts); err != nil {
					return throwRangeError(realm, err.Error())
				}
				if len(headers) > 0 {
					if err := w.Write(headers); err != nil {
						return throwError(realm, err.Error())
					}
				}
				for i := 0; i < n; i++ {
					recVal := recsObj.Get(coldmoon.NewIntegerIndexPropertyKey(coldmoon.JSInt(i)))
					ro, ok := recVal.GetObject()
					if !ok {
						return throwTypeError(realm, "record entries must be objects")
					}
					row := make([]string, len(headers))
					for j, h := range headers {
						v := ro.Get(coldmoon.NewStringPropertyKey(h))
						if !isNullish(v) {
							row[j] = formatValue(v)
						}
					}
					if err := w.Write(row); err != nil {
						return throwError(realm, err.Error())
					}
				}
				w.Flush()
				if err := w.Error(); err != nil {
					return throwError(realm, err.Error())
				}
				return coldmoon.NewStringValue(buf.String())
			}),
		}, coldmoon.CompletionValue{}
	}
}
