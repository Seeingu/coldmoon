package std

import (
	"strconv"
	"sync"
	"testing"

	"github.com/Seeingu/coldmoon/coldmoon"
)

type fuzzStdHarness struct {
	mu      sync.Mutex
	agent   *coldmoon.Agent
	realm   *coldmoon.Realm
	oneArg  []coldmoon.ObjectType
	sprintf coldmoon.ObjectType
	match   coldmoon.ObjectType
}

var (
	stdFuzzOnce sync.Once
	stdFuzzEnv  *fuzzStdHarness
)

func getStdFuzzHarness(t testing.TB) *fuzzStdHarness {
	stdFuzzOnce.Do(func() {
		coldmoon.InitializeConstants()
		agent := coldmoon.NewAgent()
		coldmoon.InitializeHostDefinedRealm(agent, nil)
		realm := agent.CurrentRealm()
		Register(realm, Options{Capabilities: PureCapabilities()})

		bootstrap := `
import * as csv from "std:csv";
import * as url from "std:url";
import * as enc from "std:encoding";
import * as fmt from "std:fmt";
import * as path from "std:path";
import * as strings from "std:strings";

globalThis.__fuzzOneArg = [
  csv.parse,
  csv.parseRecords,
  url.parse,
  url.parseQuery,
  url.isValid,
  url.decodeComponent,
  enc.base64Encode,
  enc.base64Decode,
  enc.base64UrlDecode,
  enc.hexDecode,
  enc.utf8Decode,
  enc.jsonParse,
  path.clean,
  path.normalize,
  path.dirname,
  path.basename,
  path.extname,
  path.parse,
  strings.lines,
  strings.words,
  strings.camelCase,
  strings.snakeCase,
  strings.kebabCase,
  strings.dedent,
  strings.reverse,
  strings.escapeHTML,
  strings.unescapeHTML,
];
globalThis.__fuzzSprintf = fmt.sprintf;
globalThis.__fuzzPathMatch = path.match;
`
		if _, err := coldmoon.EvaluateSource(coldmoon.Source{
			Text:   bootstrap,
			Name:   "fuzz-bootstrap.js",
			Kind:   coldmoon.SourceModule,
			Syntax: coldmoon.SyntaxJS,
		}, realm); err != nil {
			panic("std fuzz bootstrap failed: " + err.Error())
		}

		h := &fuzzStdHarness{agent: agent, realm: realm}
		arrVal := realm.GlobalObject.Get(coldmoon.NewStringPropertyKey("__fuzzOneArg"))
		arrObj := arrVal.(*coldmoon.ObjectValue).Object.Ref()
		length := int(arrObj.Get(coldmoon.NewStringPropertyKey("length")).(*coldmoon.NumberValue).Data)
		for i := 0; i < length; i++ {
			fnVal := arrObj.Get(coldmoon.NewStringPropertyKey(strconv.Itoa(i)))
			h.oneArg = append(h.oneArg, fnVal.(*coldmoon.ObjectValue).Object.Ref())
		}
		h.sprintf = realm.GlobalObject.Get(coldmoon.NewStringPropertyKey("__fuzzSprintf")).(*coldmoon.ObjectValue).Object.Ref()
		h.match = realm.GlobalObject.Get(coldmoon.NewStringPropertyKey("__fuzzPathMatch")).(*coldmoon.ObjectValue).Object.Ref()
		stdFuzzEnv = h
	})
	if stdFuzzEnv == nil {
		t.Fatal("std fuzz harness failed to initialize")
	}
	return stdFuzzEnv
}

func FuzzStdParsers(f *testing.F) {
	seeds := []string{
		"",
		"a,b,c\n1,\"two,3\",4\r\n\"line\nbreak\",5",
		"\"unterminated,quote",
		"http://user:pass@[::1]:8080/a/b?x=1&y=2#frag",
		"https://example.com/%ZZ?bad=%2",
		"aGVsbG8gd29ybGQ=",
		"deadbeef",
		`{"a":1,"b":[true,null,"hi"]}`,
		`{"broken":`,
		"%s %d %.2f %08x %#v %j %%",
		"%999999999s",
		"%-+012.3f",
		"/a/b/../c//d.ts",
		"*.ts",
		"[unclosed",
		"  hello_world-Test\n  你好世界\n",
		"<b>&amp;&lt;script&gt;</b>",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 1024 {
			return
		}
		h := getStdFuzzHarness(t)
		h.mu.Lock()
		defer h.mu.Unlock()

		arg := coldmoon.NewStringValue(input)
		for _, fn := range h.oneArg {
			// Abrupt JS throw completions are expected for malformed input; only Go panics fail.
			_ = fn.Call(coldmoon.UndefinedValue, coldmoon.ArgumentsList{arg})
		}
		_ = h.sprintf.Call(coldmoon.UndefinedValue, coldmoon.ArgumentsList{arg, coldmoon.NewNumberValue(42)})
		_ = h.match.Call(coldmoon.UndefinedValue, coldmoon.ArgumentsList{arg, coldmoon.NewStringValue("a/b.ts")})
	})
}
