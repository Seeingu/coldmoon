package std

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStdHTTPClientAgainstGoServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Test", "coldmoon")
			fmt.Fprint(w, `{"message":"hello"}`)
		case "/echo":
			body, _ := io.ReadAll(r.Body)
			w.Header().Set("X-Method", r.Method)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write(body)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, "nope")
		}
	}))
	defer srv.Close()

	opts := DefaultOptions()
	opts.Env = map[string]string{"SERVER_URL": srv.URL}
	_, realm, _ := newTestRealm(t, opts)

	evalTSModule(t, realm, `
import * as http from "std:http";
import * as env from "std:env";
import { equal, deepEqual, assert } from "std:assert";

const base = env.require("SERVER_URL");
equal(http.STATUS.OK, 200);
equal(http.statusText(404), "Not Found");

const res = await http.get(base + "/json");
equal(res.status, 200);
equal(res.ok, true);
equal(res.header("x-test"), "coldmoon");
deepEqual(res.json(), { message: "hello" });

const postRes = await http.post(base + "/echo", { a: 42 });
equal(postRes.status, 201);
equal(postRes.header("x-method"), "POST");
deepEqual(postRes.json(), { a: 42 });

const putRes = await http.put(base + "/echo", "updated");
equal(putRes.header("x-method"), "PUT");
equal(putRes.text(), "updated");

const delRes = await http.del(base + "/echo");
equal(delRes.header("x-method"), "DELETE");

const nf = await http.get(base + "/missing");
equal(nf.status, 404);
assert(!nf.ok);
`)
}

func TestStdHTTPServeAndClientRoundTrip(t *testing.T) {
	_, realm, _ := newTestRealm(t, DefaultOptions())

	evalTSModule(t, realm, `
import * as http from "std:http";
import { equal, deepEqual } from "std:assert";

const server = http.serve({ host: "127.0.0.1", port: 0 }, async (req) => {
  if (req.path === "/ping") {
    return "pong";
  }
  if (req.path === "/echo") {
    return { status: 201, json: { method: req.method, data: req.json() } };
  }
  if (req.path === "/boom") {
    throw new Error("handler failure");
  }
  return { status: 404, body: "not found" };
});

try {
  const ping = await http.get(server.url + "/ping");
  equal(ping.status, 200);
  equal(ping.text(), "pong");

  const echo = await http.post(server.url + "/echo", { hi: true });
  equal(echo.status, 201);
  deepEqual(echo.json(), { method: "POST", data: { hi: true } });

  const errRes = await http.get(server.url + "/boom");
  equal(errRes.status, 500);
} finally {
  server.close();
}
`)
}
