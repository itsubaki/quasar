package handler_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/itsubaki/qasm/compiler"
	"github.com/itsubaki/quasar/execlog"
	quasarv1 "github.com/itsubaki/quasar/gen/quasar/v1"
	"github.com/itsubaki/quasar/handler"
	"github.com/itsubaki/quasar/store"
)

func ExampleQuasarService_Format() {
	svc := &handler.QuasarService{}
	resp, err := svc.Format(context.Background(), connect.NewRequest(&quasarv1.FormatRequest{
		Code: "OPENQASM 3.0;qubit[2] q;",
	}))
	if err != nil {
		panic(err)
	}

	fmt.Print(resp.Msg.Code)

	// Output:
	// OPENQASM 3.0;
	// qubit[2] q;
}

func ExampleQuasarService_Simulate() {
	slog.SetDefault(slog.New(slog.DiscardHandler))

	code := `
	OPENQASM 3.0;

gate x q { U(pi, 0, pi) q; gphase(-pi/2); }
gate h q { U(pi/2.0, 0, pi) q; gphase(-pi/4); }
gate cx c, t { ctrl @ U(pi, 0, pi) c, t; ctrl @ gphase(-pi/2) c; }
gate crz(theta) c, t { ctrl @ U(0, 0, theta) c, t; }

def qft(qubit[3] q) {
    h q[0];
    crz(pi/2) q[0], q[1];
    crz(pi/4) q[0], q[2];

    h q[1];
    crz(pi/2) q[1], q[2];

    h q[2];

    // swap
    cx q[0], q[2];
    cx q[2], q[0];
    cx q[0], q[2];
}

qubit[3] q;
x q[2];
qft(q);
	`

	service := &handler.QuasarService{}
	resp, err := service.Simulate(context.Background(), connect.NewRequest(&quasarv1.SimulateRequest{
		Code: code,
	}))
	if err != nil {
		panic(err)
	}

	for _, s := range resp.Msg.States {
		fmt.Printf("%s (%+.4f %+.4f): %.4f\n",
			s.BinaryString,
			s.Amplitude.Real,
			s.Amplitude.Imag,
			s.Probability,
		)
	}

	// Output:
	// [000] (+0.3536 +0.0000): 0.1250
	// [001] (+0.2500 +0.2500): 0.1250
	// [010] (+0.0000 +0.3536): 0.1250
	// [011] (-0.2500 +0.2500): 0.1250
	// [100] (-0.3536 +0.0000): 0.1250
	// [101] (-0.2500 -0.2500): 0.1250
	// [110] (+0.0000 -0.3536): 0.1250
	// [111] (+0.2500 -0.2500): 0.1250
}

func TestQuasarService_Simulate(t *testing.T) {
	slog.SetDefault(slog.New(slog.DiscardHandler))

	cases := []struct {
		code   string
		errMsg string
	}{
		{
			code:   "invalid",
			errMsg: "invalid_argument: 1:7: no viable alternative at input 'invalid'",
		},
		{
			code:   "qubit[12] q;",
			errMsg: "invalid_argument: operation[0]: need=12, max=10: too many qubits",
		},
		{
			code:   "",
			errMsg: "invalid_argument: code not found",
		},
		{
			code:   "qubit[ q;",
			errMsg: `invalid_argument: 1:8: mismatched input ';' expecting ']'`,
		},
		{
			code:   `qubit[ q; include "private.qasm";`,
			errMsg: `invalid_argument: 1:8: mismatched input ';' expecting ']'`,
		},
		{
			code:   "OPENQASM 3.0;",
			errMsg: "invalid_argument: qubits not found",
		},
	}

	svc := &handler.QuasarService{
		MaxQubits: 10,
		Store:     &store.MemoryStore{},
	}

	for _, c := range cases {
		resp, err := svc.Simulate(t.Context(), connect.NewRequest(&quasarv1.SimulateRequest{
			Code: c.code,
		}))
		if err != nil && err.Error() == c.errMsg {
			continue
		}

		t.Errorf("expected error but got response: resp=%+v, err=%v", resp, err)
	}
}

func TestQuasarService_Edit(t *testing.T) {
	cases := []struct {
		id     string
		errMsg string
	}{
		{
			id:     "", // empty
			errMsg: "invalid_argument: id not found",
		},
		{
			id:     "example",
			errMsg: "not_found: no such entity",
		},
	}

	svc := &handler.QuasarService{
		MaxQubits: 10,
		Store:     &store.MemoryStore{},
	}

	for _, c := range cases {
		resp, err := svc.Edit(t.Context(), connect.NewRequest(&quasarv1.EditRequest{
			Id: c.id,
		}))
		if err != nil && err.Error() == c.errMsg {
			continue
		}

		t.Errorf("expected error but got response: resp=%+v, err=%v", resp, err)
	}
}

func TestQuasarService_Share(t *testing.T) {
	cases := []struct {
		code   string
		errMsg string
	}{
		{
			code:   "", // empty
			errMsg: "invalid_argument: code not found",
		},
		{
			code:   strings.Repeat("qubit[2] q;", 2<<12),
			errMsg: "invalid_argument: code size exceeds 65536 bytes",
		},
	}

	svc := &handler.QuasarService{
		MaxQubits: 10,
		Store:     &store.MemoryStore{},
	}

	for _, c := range cases {
		resp, err := svc.Share(t.Context(), connect.NewRequest(&quasarv1.ShareRequest{
			Code: c.code,
		}))
		if err != nil && err.Error() == c.errMsg {
			continue
		}

		t.Errorf("expected error but got response: resp=%+v, err=%v", resp, err)
	}
}

func TestQuasarService_Validate(t *testing.T) {
	cases := []struct {
		code   string
		want   bool
		line   int32
		column int32
		errMsg string
	}{
		{
			code: "OPENQASM 3.0;",
			want: true,
		},
		{
			code:   "",
			errMsg: "invalid_argument: code not found",
		},
		{
			code:   "qubit[ q;",
			want:   false,
			line:   1,
			column: 8,
		},
		{
			code:   `include /* comment */ "private.qasm"; qubit q;`,
			want:   false,
			line:   1,
			column: 8,
		},
	}

	svc := &handler.QuasarService{
		MaxQubits: 10,
		Store:     &store.MemoryStore{},
	}

	for _, c := range cases {
		resp, err := svc.Validate(t.Context(), connect.NewRequest(&quasarv1.ValidateRequest{
			Code: c.code,
		}))
		if err != nil {
			if err.Error() != c.errMsg {
				t.Errorf("got=%v, want=%v", err.Error(), c.errMsg)
			}

			continue
		}

		if resp.Msg.Valid != c.want {
			t.Errorf("got=%v, want=%v", resp.Msg.Valid, c.want)
		}

		if resp.Msg.Line != nil && *resp.Msg.Line != c.line {
			t.Errorf("got=%v, want=%v", *resp.Msg.Line, c.line)
		}

		if resp.Msg.Column != nil && *resp.Msg.Column != c.column {
			t.Errorf("got=%v, want=%v", *resp.Msg.Column, c.column)
		}
	}
}

func TestCodeSizeLimits(t *testing.T) {
	slog.SetDefault(slog.New(slog.DiscardHandler))

	cases := []struct {
		name   string
		size   int
		errMsg string
	}{
		{
			name: "at limit",
			size: 64 * 1024,
		},
		{
			name: "below limit",
			size: 64*1024 - 1,
		},
		{
			name:   "above limit",
			size:   64*1024 + 1,
			errMsg: "invalid_argument: code size exceeds 65536 bytes",
		},
	}

	svc := &handler.QuasarService{}
	const prefix = "qubit q; //"

	for _, c := range cases {
		code := prefix + strings.Repeat("x", c.size-len(prefix))
		if _, err := svc.Validate(t.Context(), connect.NewRequest(&quasarv1.ValidateRequest{
			Code: code,
		})); err != nil {
			if err.Error() != c.errMsg {
				t.Errorf("got=%v, want=%v", err, c.errMsg)
			}
		} else {
			if c.errMsg != "" {
				t.Errorf("got=nil, want=%v", c.errMsg)
			}
		}

		if _, err := svc.Simulate(t.Context(), connect.NewRequest(&quasarv1.SimulateRequest{
			Code: code,
		})); err != nil {
			if err.Error() != c.errMsg {
				t.Errorf("got=%v, want=%v", err, c.errMsg)
			}
		} else {
			if c.errMsg != "" {
				t.Errorf("got=nil, want=%v", c.errMsg)
			}
		}
	}
}

func TestRequestSizeLimits(t *testing.T) {
	cases := []struct {
		name       string
		method     string
		code       string
		compressed bool
		statusCode int
		errCode    string
	}{
		{
			name:       "Simulate uncompressed",
			method:     "Simulate",
			code:       strings.Repeat("x", 512*1024),
			compressed: false,
			statusCode: http.StatusTooManyRequests,
			errCode:    "resource_exhausted",
		},
		{
			name:       "Simulate gzip",
			method:     "Simulate",
			code:       strings.Repeat("x", 512*1024),
			compressed: true,
			statusCode: http.StatusTooManyRequests,
			errCode:    "resource_exhausted",
		},
		{
			name:       "Validate uncompressed",
			method:     "Validate",
			code:       strings.Repeat("x", 512*1024),
			compressed: false,
			statusCode: http.StatusTooManyRequests,
			errCode:    "resource_exhausted",
		},
		{
			name:       "Validate gzip",
			method:     "Validate",
			code:       strings.Repeat("x", 512*1024),
			compressed: true,
			statusCode: http.StatusTooManyRequests,
			errCode:    "resource_exhausted",
		},
		{
			name:       "Format uncompressed",
			method:     "Format",
			code:       strings.Repeat("x", 512*1024),
			statusCode: http.StatusTooManyRequests,
			errCode:    "resource_exhausted",
		},
		{
			name:       "Format gzip",
			method:     "Format",
			code:       strings.Repeat("x", 512*1024),
			compressed: true,
			statusCode: http.StatusTooManyRequests,
			errCode:    "resource_exhausted",
		},
		{
			name:       "Share uncompressed",
			method:     "Share",
			code:       strings.Repeat("x", 512*1024),
			compressed: false,
			statusCode: http.StatusTooManyRequests,
			errCode:    "resource_exhausted",
		},
		{
			name:       "Share gzip",
			method:     "Share",
			code:       strings.Repeat("x", 512*1024),
			compressed: true,
			statusCode: http.StatusTooManyRequests,
			errCode:    "resource_exhausted",
		},
		{
			name:       "Edit uncompressed",
			method:     "Edit",
			code:       strings.Repeat("x", 512*1024),
			compressed: false,
			statusCode: http.StatusTooManyRequests,
			errCode:    "resource_exhausted",
		},
		{
			name:       "Edit gzip",
			method:     "Edit",
			code:       strings.Repeat("x", 512*1024),
			compressed: true,
			statusCode: http.StatusTooManyRequests,
			errCode:    "resource_exhausted",
		},
		{
			// Preserve the full 64 KiB source allowance even with six-byte JSON escapes.
			name:       "Share escaped source at limit",
			method:     "Share",
			code:       strings.Repeat("\x01", 64*1024),
			statusCode: http.StatusOK,
		},
	}

	h, err := handler.New("", 1, 1, &store.MemoryStore{}, nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range cases {
		body, err := json.Marshal(map[string]string{
			"code": c.code,
		})
		if err != nil {
			t.Fatal(err)
		}

		if c.compressed {
			var zipped bytes.Buffer
			w := gzip.NewWriter(&zipped)
			if _, err := w.Write(body); err != nil {
				t.Fatal(err)
			}

			if err := w.Close(); err != nil {
				t.Fatal(err)
			}

			body = zipped.Bytes()
		}

		req := httptest.NewRequest(http.MethodPost, "/quasar.v1.QuasarService/"+c.method, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if c.compressed {
			req.Header.Set("Content-Encoding", "gzip")
		}

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != c.statusCode {
			t.Fatalf("status=%d, want=%d response=%s", rec.Code, c.statusCode, rec.Body.String())
		}

		var result struct {
			Code string `json:"code"`
		}

		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}

		if result.Code != c.errCode {
			t.Errorf("code=%s, want=%s response=%s", result.Code, c.errCode, rec.Body.String())
		}
	}
}

func TestSimulateClientHeaders(t *testing.T) {
	for _, tc := range []struct {
		name      string
		forwarded string
		peer      string
		wantIP    string
	}{
		{name: "forwarded IPv4", forwarded: "203.0.113.5", peer: "192.0.2.1:12345", wantIP: "203.0.113.5"},
		{name: "forwarded IPv6", forwarded: "2001:db8::5", peer: "192.0.2.1:12345", wantIP: "2001:db8::5"},
		{name: "mapped IPv4", forwarded: "::ffff:203.0.113.5", peer: "192.0.2.1:12345", wantIP: "203.0.113.5"},
		{name: "missing header", peer: "192.0.2.1:12345", wantIP: "192.0.2.1"},
		{name: "invalid header", forwarded: "not-an-ip", peer: "[::1]:12345", wantIP: "::1"},
		{name: "IP list rejected", forwarded: "203.0.113.5, 203.0.113.6", peer: "192.0.2.1:12345", wantIP: "192.0.2.1"},
	} {
		var output bytes.Buffer
		h, err := handler.New("test", 1, 1, nil, &execlog.StdOutLogger{Writer: &output})
		if err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequest(http.MethodPost, "/quasar.v1.QuasarService/Simulate", strings.NewReader(`{"code":"qubit q;"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Quasar-Client-IP", tc.forwarded)
		req.Header.Set("User-Agent", "Mozilla/5.0 quasar-test")
		req.RemoteAddr = tc.peer
		rec := httptest.NewRecorder()

		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d response=%s", rec.Code, rec.Body.String())
		}

		var entry execlog.Entry
		if err := json.Unmarshal(output.Bytes(), &entry); err != nil {
			t.Fatal(err)
		}

		if entry.ClientIP != tc.wantIP || entry.UserAgent != "Mozilla/5.0 quasar-test" {
			t.Fatalf("client_ip=%q user_agent=%q, want client_ip=%q", entry.ClientIP, entry.UserAgent, tc.wantIP)
		}

		if entry.Protocol != "connect" {
			t.Fatalf("protocol=%q, want connect", entry.Protocol)
		}
	}
}

func TestIncludeNotAllowed(t *testing.T) {
	slog.SetDefault(slog.New(slog.DiscardHandler))

	cases := []struct {
		name string
		code string
	}{
		{
			name: "top level",
			code: `include "private.qasm"; qubit q;`,
		},
		{
			name: "inactive branch",
			code: `qubit q; if (false) { include "private.qasm"; }`,
		},
		{
			name: "unused function",
			code: `def unused(qubit q) { include "private.qasm"; } qubit q;`,
		},
		{
			name: "after infinite loop",
			code: `qubit q; while (true) {} include "private.qasm";`,
		},
		{
			name: "intervening whitespace",
			code: "include \n\"private.qasm\"; qubit q;",
		},
	}

	svc := &handler.QuasarService{
		MaxQubits: 1,
	}

	for _, c := range cases {
		if _, err := svc.Simulate(t.Context(), connect.NewRequest(&quasarv1.SimulateRequest{
			Code: c.code,
		})); connect.CodeOf(err) != connect.CodeInvalidArgument || !errors.Is(err, compiler.ErrIncludeNotAllowed) {
			t.Errorf("%s: got %v, want invalid_argument: include is not allowed", c.name, err)
		}

		if _, err := svc.Validate(t.Context(), connect.NewRequest(&quasarv1.ValidateRequest{
			Code: c.code,
		})); connect.CodeOf(err) != connect.CodeInvalidArgument || !errors.Is(err, compiler.ErrIncludeNotAllowed) {
			t.Errorf("%s: got %v, want invalid_argument: include is not allowed", c.name, err)
		}
	}
}

func TestLexicalErrorWithoutInclude(t *testing.T) {
	const code = "qubit q;\n$ U(pi,0,pi) q;"
	svc := &handler.QuasarService{MaxQubits: 1}

	if _, err := svc.Simulate(t.Context(), connect.NewRequest(&quasarv1.SimulateRequest{
		Code: code,
	})); connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "token recognition error") {
		t.Errorf("Simulate: got %v, want lexical error", err)
	}

	resp, err := svc.Validate(t.Context(), connect.NewRequest(&quasarv1.ValidateRequest{
		Code: code,
	}))
	if err != nil {
		t.Fatal(err)
	}

	if resp.Msg.Valid || resp.Msg.Line == nil || *resp.Msg.Line != 2 || resp.Msg.Column == nil || *resp.Msg.Column != 0 ||
		resp.Msg.Message == nil || !strings.Contains(*resp.Msg.Message, "token recognition error") {
		t.Errorf("Validate: got %v, want lexical error at 2:0", resp.Msg)
	}
}

func TestIncludeTextIsAllowed(t *testing.T) {
	cases := []struct {
		name     string
		code     string
		simulate bool
	}{
		{
			name:     "line comment",
			code:     "// include \"private.qasm\";\nqubit q;",
			simulate: true,
		},
		{
			name:     "block comment",
			code:     `/* include "private.qasm"; */ qubit q;`,
			simulate: true,
		},
		{
			name:     "identifier",
			code:     `int include_count = 1; qubit q;`,
			simulate: true,
		},
		{
			name:     "built-in standard gates",
			code:     `include "stdgates.inc"; qubit q; x q;`,
			simulate: true,
		},
	}

	svc := &handler.QuasarService{
		MaxQubits: 1,
	}

	for _, c := range cases {
		if c.simulate {
			if _, err := svc.Simulate(t.Context(), connect.NewRequest(&quasarv1.SimulateRequest{
				Code: c.code,
			})); err != nil {
				t.Fatal(err)
			}
		}

		resp, err := svc.Validate(t.Context(), connect.NewRequest(&quasarv1.ValidateRequest{
			Code: c.code,
		}))
		if err != nil || !resp.Msg.Valid {
			t.Fatalf("resp=%v err=%v", resp, err)
		}
	}
}

func TestQuasarService_simulateCircuitIR(t *testing.T) {
	cases := []struct {
		name string
		code string
		want []string
	}{
		{
			name: "fractional power of controlled user gate",
			code: `OPENQASM 3.1;
				gate x q { U(pi, 0, pi) q; gphase(-pi/2); }
				qubit[2] q;
				x q[0];
				pow(0.5) @ ctrl @ x q[0], q[1];
				pow(0.5) @ ctrl @ x q[0], q[1];`,
			want: []string{
				"11",
			},
		},
		{
			name: "register order and overlapping alias",
			code: `qubit[2] z; qubit a; let alias = z[0]; U(pi, 0, pi) alias; gphase(-pi/2);`,
			want: []string{
				"10",
				"0",
			},
		},
		{
			name: "hardware qubits in label order",
			code: `U(pi, 0, pi) $7; gphase(-pi/2); U(0, 0, 0) $2; let alias = $7;`,
			want: []string{
				"0",
				"1",
			},
		},
	}

	for _, c := range cases {
		svc := &handler.QuasarService{
			MaxQubits: 3,
		}

		resp, err := svc.Simulate(t.Context(), connect.NewRequest(&quasarv1.SimulateRequest{
			Code: c.code,
		}))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if len(resp.Msg.States) != 1 {
			t.Errorf("%s: got %v, want one state", c.name, resp.Msg.States)
			continue
		}

		if state := resp.Msg.States[0]; !slices.Equal(state.BinaryString, c.want) || state.Probability != 1 ||
			state.Amplitude.Real != 1 || state.Amplitude.Imag != 0 {
			t.Errorf("%s: got %v, want %v with probability and amplitude 1", c.name, state, c.want)
		}
	}
}

func TestQuasarService_format(t *testing.T) {
	cases := []struct {
		name string
		code string
		want string
	}{
		{
			name: "block and comment",
			code: "OPENQASM 3.0;gate x q{U(pi,0,pi) q;} // comment\nqubit q;x q;",
			want: "OPENQASM 3.0;\ngate x q {\n    U(pi, 0, pi) q;\n} // comment\nqubit q;\nx q;\n",
		},
		{
			name: "include is not resolved and code is not evaluated",
			code: `include "nonexistent.qasm";while(true){unknown q;}`,
			want: "include \"nonexistent.qasm\";\nwhile (true) {\n    unknown q;\n}\n",
		},
		{
			name: "at limit",
			code: "//" + strings.Repeat("x", 64*1024-2),
			want: "//" + strings.Repeat("x", 64*1024-2) + "\n",
		},
	}

	svc := &handler.QuasarService{}
	for _, c := range cases {
		resp, err := svc.Format(t.Context(), connect.NewRequest(&quasarv1.FormatRequest{
			Code: c.code,
		}))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if resp.Msg.Code != c.want {
			t.Errorf("%s: got %q, want %q", c.name, resp.Msg.Code, c.want)
		}

		// Formatting can expand source beyond the request size limit.
		if len(resp.Msg.Code) > 64*1024 {
			continue
		}

		formatted, err := svc.Format(t.Context(), connect.NewRequest(&quasarv1.FormatRequest{
			Code: resp.Msg.Code,
		}))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if formatted.Msg.Code != c.want {
			t.Errorf("%s: got %q, want %q", c.name, formatted.Msg.Code, c.want)
		}
	}
}
