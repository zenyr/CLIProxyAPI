package management

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/clienterror"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestAPICallBinaryResponse(t *testing.T) {
	payload := []byte{0, 255, 128, 65, 0, 10}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(payload)
	}))
	defer upstream.Close()
	h := &Handler{cfg: &config.Config{}}
	router := gin.New()
	router.POST("/", func(c *gin.Context) { c.Set(ConfigV8ContextKey, true); h.APICall(c) })
	for _, encoding := range []string{"base64", "invalid"} {
		request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"method":"GET","url":"`+upstream.URL+`","response_encoding":"`+encoding+`"}`))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if encoding == "invalid" {
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("invalid encoding status = %d", recorder.Code)
			}
			continue
		}
		var response apiCallResponse
		if errDecode := json.Unmarshal(recorder.Body.Bytes(), &response); errDecode != nil {
			t.Fatal(errDecode)
		}
		decoded, errDecode := base64.StdEncoding.DecodeString(response.Body)
		if errDecode != nil {
			t.Fatal(errDecode)
		}
		if recorder.Code != http.StatusOK || response.StatusCode != http.StatusCreated || response.BodyEncoding != "base64" || !bytes.Equal(decoded, payload) {
			t.Fatalf("binary response did not round trip: %+v", response)
		}
	}
}

func TestAPICallLegacyIgnoresResponseEncoding(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("unchanged"))
	}))
	defer upstream.Close()
	h := &Handler{cfg: &config.Config{}}
	router := gin.New()
	router.POST("/legacy", h.APICall)
	router.POST("/v8", func(c *gin.Context) { c.Set(ConfigV8ContextKey, true); h.APICall(c) })
	for _, encoding := range []string{`"base64"`, `"invalid"`, `42`, `{}`} {
		for _, path := range []string{"/legacy", "/v8"} {
			t.Run(path+encoding, func(t *testing.T) {
				request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"method":"GET","url":"`+upstream.URL+`","response_encoding":`+encoding+`}`))
				request.Header.Set("Content-Type", "application/json")
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, request)
				if path == "/v8" && encoding != `"base64"` {
					if recorder.Code != http.StatusBadRequest {
						t.Fatalf("invalid encoding status = %d", recorder.Code)
					}
					return
				}
				var response apiCallResponse
				if errDecode := json.Unmarshal(recorder.Body.Bytes(), &response); errDecode != nil {
					t.Fatal(errDecode)
				}
				if recorder.Code != http.StatusOK {
					t.Fatalf("status = %d", recorder.Code)
				}
				if path == "/legacy" && (response.Body != "unchanged" || response.BodyEncoding != "") {
					t.Fatalf("legacy response changed: %+v", response)
				}
				if path == "/legacy" && bytes.Contains(recorder.Body.Bytes(), []byte(`"body_encoding"`)) {
					t.Fatal("legacy response included body_encoding")
				}
			})
		}
	}
}

func TestAPICallClientCancelReturnsClientClosed(t *testing.T) {
	received := make(chan struct{})
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(received)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer upstream.Close()
	defer close(release)
	h := &Handler{cfg: &config.Config{}}
	router := gin.New()
	router.POST("/", h.APICall)
	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"method":"GET","url":"`+upstream.URL+`"}`)).WithContext(ctx)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		router.ServeHTTP(recorder, request)
		close(done)
	}()
	<-received
	cancel()
	<-done
	if recorder.Code != clienterror.StatusClientClosedRequest {
		t.Fatalf("status = %d, want %d", recorder.Code, clienterror.StatusClientClosedRequest)
	}
}
