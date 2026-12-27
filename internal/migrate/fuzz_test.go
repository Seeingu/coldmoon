package migrate

import (
	"testing"

	"github.com/Seeingu/coldmoon/coldmoon"
)

func FuzzMigrate(f *testing.F) {
	coldmoon.InitializeConstants()
	seeds := []string{
		`var x = 1; if (x == null) { x = 2; }`,
		`function f(a, a) { return arguments.length + arguments[0]; }`,
		`var o = { a: 1, __proto__: null }; delete o.a; "a" in o;`,
		`for (var k in obj) { console.log(k); }`,
		`do { x++; } while (x < 3);`,
		`var y = void 0; debugger;`,
		`typeof x == "object"; typeof null != "undefined";`,
		`var n = 0755; var s = "\101\0";`,
		`with (o) { x = 1; } eval("1+1"); var g = Function("return this")();`,
		`var a = [1, 2, 3]; delete a[0];`,
		`function hoist() { return x; var x = 42; }`,
		`export var val = 1 == "1" ? 2 : 3;`,
		`var broken = (`,
		`"unclosed`,
		`/* unclosed`,
		`try { var x = 1; } catch (e) { x = 2; }`,
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 2048 {
			return
		}
		if res, err := Migrate(src, Options{
			SourceName:    "fuzz.js",
			Module:        false,
			LooseEquality: LooseEqualityHelper,
			TypeofNull:    TypeofNullCompat,
		}); err == nil && res != nil {
			_ = coldmoon.CheckSourceDiagnostics(coldmoon.Source{
				Text:   res.Code,
				Name:   "fuzz.js",
				Kind:   coldmoon.SourceScript,
				Syntax: coldmoon.SyntaxJS,
			}, nil)
		}

		if res, err := Migrate(src, Options{
			SourceName:    "fuzz.mjs",
			Module:        true,
			LooseEquality: LooseEqualityStrict,
			TypeofNull:    TypeofNullNative,
		}); err == nil && res != nil {
			_ = coldmoon.CheckSourceDiagnostics(coldmoon.Source{
				Text:   res.Code,
				Name:   "fuzz.mjs",
				Kind:   coldmoon.SourceModule,
				Syntax: coldmoon.SyntaxJS,
			}, nil)
		}
	})
}
