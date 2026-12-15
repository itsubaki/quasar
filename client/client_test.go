package client_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/itsubaki/quasar/client"
	quasarv1 "github.com/itsubaki/quasar/gen/quasar/v1"
	"github.com/itsubaki/quasar/gen/quasar/v1/quasarv1connect"
	"github.com/itsubaki/quasar/handler"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func ExampleClient_Format() {
	h, err := handler.New("", 1, 1, nil, nil)
	if err != nil {
		panic(err)
	}

	srv := httptest.NewServer(h)
	defer srv.Close()

	code, err := client.New(srv.URL, srv.Client()).Format(context.Background(), "OPENQASM 3.0;qubit[2] q;")
	if err != nil {
		panic(err)
	}

	fmt.Print(code)

	// Output:
	// OPENQASM 3.0;
	// qubit[2] q;
}

func ExampleClient_Simulate() {
	srv := newMock()
	defer srv.Close()

	states, err := client.New(srv.URL, srv.Client()).Simulate(
		context.Background(),
		"qubit[3] q;",
	)
	if err != nil {
		panic(err)
	}

	for _, state := range states.States {
		fmt.Println(state.BinaryString, state.Probability, state.Amplitude.Real, state.Amplitude.Imag)
	}

	// Output:
	// [101] 0.5 1 -1
}

func ExampleClient_Share() {
	srv := newMock()
	defer srv.Close()

	snippet, err := client.New(srv.URL, srv.Client()).Share(
		context.Background(),
		"qubit[3] q;",
	)
	if err != nil {
		panic(err)
	}

	fmt.Println(snippet.ID)
	fmt.Println(snippet.CreatedAt.Unix())

	// Output:
	// abcd1234
	// 1234
}

func ExampleClient_Edit() {
	srv := newMock()
	defer srv.Close()

	snippet, err := client.New(srv.URL, srv.Client()).Edit(
		context.Background(),
		"abcd1234",
	)
	if err != nil {
		panic(err)
	}

	fmt.Println(snippet.ID)
	fmt.Println(snippet.Code)
	fmt.Println(snippet.CreatedAt.Unix())

	// Output:
	// abcd1234
	// qubit[3] q;
	// 1234
}

func ExampleClient_Validate() {
	srv := newMock()
	defer srv.Close()

	result, err := client.New(srv.URL, srv.Client()).Validate(
		context.Background(),
		"qubit[3] q;",
	)
	if err != nil {
		panic(err)
	}

	fmt.Println(result.Valid)
	fmt.Println(*result.Line)
	fmt.Println(*result.Column)
	fmt.Println(*result.Message)

	// Output:
	// false
	// 10
	// 5
	// syntax error
}

type mock struct {
	quasarv1connect.QuasarServiceHandler
}

func newMock() *httptest.Server {
	mux := http.NewServeMux()
	mux.Handle(quasarv1connect.NewQuasarServiceHandler(&mock{}))
	return httptest.NewServer(mux)
}

func (m *mock) Simulate(
	ctx context.Context,
	req *connect.Request[quasarv1.SimulateRequest],
) (*connect.Response[quasarv1.SimulateResponse], error) {
	return connect.NewResponse(&quasarv1.SimulateResponse{
		States: []*quasarv1.SimulateResponse_State{
			{
				Probability: 0.5,
				Amplitude: &quasarv1.SimulateResponse_Amplitude{
					Real: 1.0,
					Imag: -1.0,
				},
				BinaryString: []string{"101"},
			},
		},
	}), nil
}

func (m *mock) Share(
	ctx context.Context,
	req *connect.Request[quasarv1.ShareRequest],
) (*connect.Response[quasarv1.ShareResponse], error) {
	return connect.NewResponse(&quasarv1.ShareResponse{
		Id:        "abcd1234",
		CreatedAt: &timestamppb.Timestamp{Seconds: 1234},
	}), nil
}

func (m *mock) Edit(
	ctx context.Context,
	req *connect.Request[quasarv1.EditRequest],
) (*connect.Response[quasarv1.EditResponse], error) {
	return connect.NewResponse(&quasarv1.EditResponse{
		Id:        "abcd1234",
		Code:      "qubit[3] q;",
		CreatedAt: &timestamppb.Timestamp{Seconds: 1234},
	}), nil
}

func (m *mock) Validate(
	ctx context.Context,
	req *connect.Request[quasarv1.ValidateRequest],
) (*connect.Response[quasarv1.ValidateResponse], error) {
	return connect.NewResponse(&quasarv1.ValidateResponse{
		Valid:   false,
		Line:    new(int32(10)),
		Column:  new(int32(5)),
		Message: new("syntax error"),
	}), nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestIdentityTokenDoesNotFollowRedirects(t *testing.T) {
	cases := []struct {
		statusCode int
		target     string
	}{
		{
			statusCode: http.StatusMovedPermanently,
			target:     "https://other.invalid/capture",
		},
		{
			statusCode: http.StatusMovedPermanently,
			target:     "http://original.invalid/capture",
		},
		{
			statusCode: http.StatusMovedPermanently,
			target:     "https://original.invalid/next",
		},
		{
			statusCode: http.StatusFound,
			target:     "https://other.invalid/capture",
		},
		{
			statusCode: http.StatusFound,
			target:     "http://original.invalid/capture",
		},
		{
			statusCode: http.StatusFound,
			target:     "https://original.invalid/next",
		},
		{
			statusCode: http.StatusSeeOther,
			target:     "https://other.invalid/capture",
		},
		{
			statusCode: http.StatusSeeOther,
			target:     "http://original.invalid/capture",
		},
		{
			statusCode: http.StatusSeeOther,
			target:     "https://original.invalid/next",
		},
		{
			statusCode: http.StatusTemporaryRedirect,
			target:     "https://other.invalid/capture",
		},
		{
			statusCode: http.StatusTemporaryRedirect,
			target:     "http://original.invalid/capture",
		},
		{
			statusCode: http.StatusTemporaryRedirect,
			target:     "https://original.invalid/next",
		},
		{
			statusCode: http.StatusPermanentRedirect,
			target:     "https://other.invalid/capture",
		},
		{
			statusCode: http.StatusPermanentRedirect,
			target:     "http://original.invalid/capture",
		},
		{
			statusCode: http.StatusPermanentRedirect,
			target:     "https://original.invalid/next",
		},
	}

	for _, c := range cases {
		httpClient := client.NewWithIdentityToken("dummy-token")

		var calls int
		httpClient.Transport.(*client.HeaderTransport).RoundTripper = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.String() != "https://original.invalid/start" {
				t.Fatalf("followed redirect and sent credentials to %s", r.URL)
			}

			if r.Header.Get("Authorization") != "Bearer dummy-token" {
				t.Fatal("missing original credentials")
			}

			return &http.Response{
				StatusCode: c.statusCode,
				Header:     http.Header{"Location": []string{c.target}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		})

		resp, err := httpClient.Get("https://original.invalid/start")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()

		if resp.StatusCode != c.statusCode || calls != 1 {
			t.Fatalf("status=%d calls=%d", resp.StatusCode, calls)
		}
	}
}

func TestClient_format(t *testing.T) {
	cases := []struct {
		name string
		code string
		want string
	}{
		{
			name: "program",
			code: "OPENQASM 3.0;qubit[2] q;",
			want: "OPENQASM 3.0;\nqubit[2] q;\n",
		},
		{
			name: "comment",
			code: "// comment\nqubit q;",
			want: "// comment\nqubit q;\n",
		},
	}

	h, err := handler.New("", 1, 1, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(h)
	defer srv.Close()

	c := client.New(srv.URL, srv.Client())
	for _, tc := range cases {
		code, err := c.Format(t.Context(), tc.code)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		if code != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, code, tc.want)
		}
	}
}

func TestClient_invalidFormat(t *testing.T) {
	cases := []struct {
		name   string
		code   string
		want   connect.Code
		prefix string
	}{
		{
			name:   "syntax error",
			code:   "qubit[ q;",
			want:   connect.CodeInvalidArgument,
			prefix: "format: ",
		},
		{
			name:   "empty",
			want:   connect.CodeInvalidArgument,
			prefix: "format: ",
		},
	}

	h, err := handler.New("", 1, 1, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(h)
	defer srv.Close()

	c := client.New(srv.URL, srv.Client())
	for _, tc := range cases {
		if _, err := c.Format(t.Context(), tc.code); connect.CodeOf(err) != tc.want || !strings.HasPrefix(err.Error(), tc.prefix) {
			t.Errorf("%s: got %v, want %v with prefix %q", tc.name, err, tc.want, tc.prefix)
		}
	}
}
