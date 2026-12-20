package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"

	"github.com/cucumber/godog"
	"github.com/itsubaki/quasar/handler"
	"github.com/itsubaki/quasar/store"
)

var api = &apiFeature{}

type apiFeature struct {
	header http.Header
	body   io.Reader
	resp   *httptest.ResponseRecorder
	server http.Handler
	keep   map[string]any
	close  []func() error
}

func (a *apiFeature) start() {
	h, err := handler.New(
		"", // no revision
		0,  // no limit
		1,
		&store.MemoryStore{},
		nil,
	)
	if err != nil {
		log.Fatalf("new handler: %v", err)
	}

	a.server = h
	a.keep = make(map[string]any)
}

func (a *apiFeature) reset(ctx context.Context, sc *godog.Scenario) (context.Context, error) {
	a.header = make(http.Header)
	a.resp = httptest.NewRecorder()
	a.body = nil

	return ctx, nil
}

func (a *apiFeature) replace(str string) string {
	for k, v := range a.keep {
		switch val := v.(type) {
		case string:
			str = strings.ReplaceAll(str, k, val)
		}
	}

	return str
}

func (a *apiFeature) Request(method, endpoint string) error {
	r := a.replace(endpoint)
	req := httptest.NewRequest(method, r, a.body)
	req.Header = a.header

	a.server.ServeHTTP(a.resp, req)
	return nil
}

func (a *apiFeature) SetHeader(k, v string) error {
	a.header.Add(k, v)
	return nil
}

func (a *apiFeature) SetRequestBody(body *godog.DocString) error {
	r := a.replace(body.Content)
	a.body = bytes.NewBuffer([]byte(r))

	return nil
}

func (a *apiFeature) SetFileContent(path string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read file %s: %w", path, err)
	}

	encoded, err := json.Marshal(string(content))
	if err != nil {
		return fmt.Errorf("marshal file %s: %w", path, err)
	}

	key := fmt.Sprintf("{{file:%s}}", path)
	// The placeholder is already enclosed in JSON quotes.
	a.keep[key] = string(encoded[1 : len(encoded)-1])
	return nil
}

func (a *apiFeature) ResponseCodeShouldBe(code int) error {
	if code == a.resp.Code {
		return nil
	}

	return fmt.Errorf("got=%v, want=%v", a.resp.Code, code)
}

func (a *apiFeature) ResponseShouldMatchJSON(body *godog.DocString) error {
	want := a.replace(body.Content)
	got := a.resp.Body.String()

	var expected any
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		return fmt.Errorf("unmarshal: %w", err)
	}

	var actual any
	if err := json.Unmarshal([]byte(got), &actual); err != nil {
		return fmt.Errorf("unmarshal: %w", err)
	}

	if !reflect.DeepEqual(expected, actual) {
		return fmt.Errorf("got=%v, want=%v", got, want)
	}

	return nil
}

func InitializeTestSuite(ctx *godog.TestSuiteContext) {
	ctx.BeforeSuite(func() {
		api.close = []func() error{}
		api.start()
	})

	ctx.AfterSuite(func() {
		for _, c := range api.close {
			if err := c(); err != nil {
				log.Printf("defer: %v", err)
			}
		}
	})
}

func InitializeScenario(ctx *godog.ScenarioContext) {
	ctx.Before(api.reset)

	ctx.Step(`^I set "([^"]*)" header with "([^"]*)"$`, api.SetHeader)
	ctx.Step(`^I set request body:$`, api.SetRequestBody)
	ctx.Step(`^I set file "([^"]*)"$`, api.SetFileContent)
	ctx.Step(`^I send "([^"]*)" request to "([^"]*)"$`, api.Request)
	ctx.Step(`^the response code should be (\d+)$`, api.ResponseCodeShouldBe)
	ctx.Step(`^the response should match json:$`, api.ResponseShouldMatchJSON)
}
