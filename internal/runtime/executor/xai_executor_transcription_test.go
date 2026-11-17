package executor

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/runtime/executor/helps"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/api/handlers"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/api/handlers/openai"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	coreexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdkconfig "github.com/router-for-me/CLIProxyAPI/v8/sdk/config"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

func TestXAITranscriptionRoutesAndPayloadBarrier(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, path, model string
		fields            map[string][]string
		config            config.PayloadConfig
		file              string
		wantStatus        int
		wantFields        map[string][]string
		wantFile          string
	}{
		{name: "default", path: "/v1/audio/transcriptions", file: "audio", wantStatus: 200, wantFields: map[string][]string{"model": {helps.XAITranscriptionModel}}, wantFile: "audio"},
		{name: "native alias", path: "/v1/stt", model: "xai/" + helps.XAITranscriptionModel, file: "audio", fields: map[string][]string{"language": {"ko"}, "keyterm": {"CPA", "Grok"}}, wantStatus: 200, wantFields: map[string][]string{"model": {helps.XAITranscriptionModel}, "language": {"ko"}, "keyterm": {"CPA", "Grok"}}, wantFile: "audio"},
		{name: "payload override and filter", path: "/v1/stt", file: "original", fields: map[string][]string{"language": {"ko"}, "keyterm": {"remove me"}}, config: config.PayloadConfig{
			Override: []config.PayloadRule{{Models: []config.PayloadModelRule{{Name: helps.XAITranscriptionModel, Protocol: "openai"}}, Params: map[string]any{"language": "en", "file.data": base64.StdEncoding.EncodeToString([]byte("configured"))}}},
			Filter:   []config.PayloadFilterRule{{Models: []config.PayloadModelRule{{Name: helps.XAITranscriptionModel, Protocol: "openai"}}, Params: []string{"keyterm", "model"}}},
		}, wantStatus: 200, wantFields: map[string][]string{"language": {"en"}}, wantFile: "configured"},
		{name: "file filtered", path: "/v1/stt", file: "audio", config: config.PayloadConfig{Filter: []config.PayloadFilterRule{{Models: []config.PayloadModelRule{{Name: helps.XAITranscriptionModel, Protocol: "openai"}}, Params: []string{"file"}}}}, wantStatus: 400},
		{name: "no file", path: "/v1/stt", wantStatus: 400},
		{name: "wrong model", path: "/v1/stt", model: "grok-tts", file: "audio", wantStatus: 400},
		{name: "stream unsupported", path: "/v1/stt", fields: map[string][]string{"stream": {"true"}}, file: "audio", wantStatus: 400},
		{name: "text format unsupported", path: "/v1/stt", fields: map[string][]string{"response_format": {"text"}}, file: "audio", wantStatus: 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/v1/stt" || r.Header.Get("Authorization") != "Bearer oauth-test-token" {
					t.Errorf("unexpected request: %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
				}
				reader, err := r.MultipartReader()
				if err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				fields := map[string][]string{}
				order := []string{}
				file := ""
				for {
					part, errNext := reader.NextPart()
					if errNext == io.EOF {
						break
					}
					if errNext != nil {
						t.Error(errNext)
						return
					}
					data, errRead := io.ReadAll(part)
					if errRead != nil {
						t.Error(errRead)
						return
					}
					order = append(order, part.FormName())
					if part.FileName() != "" {
						file = string(data)
					} else {
						fields[part.FormName()] = append(fields[part.FormName()], string(data))
					}
				}
				if len(order) == 0 || order[len(order)-1] != "file" {
					t.Errorf("file must be last: %v", order)
				}
				if !reflect.DeepEqual(fields, tc.wantFields) || file != tc.wantFile {
					t.Errorf("fields=%v file=%q, want %v %q", fields, file, tc.wantFields, tc.wantFile)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"text":"안녕하세요","duration":1.25,"words":[]}`))
			}))
			defer upstream.Close()
			manager := coreauth.NewManager(nil, &coreauth.RoundRobinSelector{}, nil)
			manager.RegisterExecutor(NewXAIExecutor(&config.Config{Payload: tc.config}))
			auth := &coreauth.Auth{ID: "transcription-" + tc.name, Provider: "xai", Status: coreauth.StatusActive, Attributes: map[string]string{"base_url": upstream.URL + "/v1", "auth_kind": "oauth"}, Metadata: map[string]any{"access_token": "oauth-test-token"}}
			if _, err := manager.Register(context.Background(), auth); err != nil {
				t.Fatal(err)
			}
			registry.GetGlobalRegistry().RegisterClient(auth.ID, "xai", []*registry.ModelInfo{{ID: helps.XAITranscriptionModel}})
			defer registry.GetGlobalRegistry().UnregisterClient(auth.ID)
			manager.RefreshSchedulerEntry(auth.ID)
			handler := openai.NewOpenAIAPIHandler(handlers.NewBaseAPIHandlers(&sdkconfig.SDKConfig{}, manager))
			router := gin.New()
			router.POST("/v1/stt", handler.AudioTranscriptions)
			router.POST("/v1/audio/transcriptions", handler.AudioTranscriptions)
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			if tc.model != "" {
				_ = writer.WriteField("model", tc.model)
			}
			for key, values := range tc.fields {
				for _, value := range values {
					_ = writer.WriteField(key, value)
				}
			}
			if tc.file != "" {
				part, err := writer.CreateFormFile("file", "test.mp3")
				if err != nil {
					t.Fatal(err)
				}
				_, _ = part.Write([]byte(tc.file))
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("POST", tc.path, &body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != tc.wantStatus {
				t.Fatalf("status=%d want=%d body=%s", response.Code, tc.wantStatus, response.Body.String())
			}
			if tc.wantStatus == 200 {
				if calls != 1 || ojson.Get(response.Body.String(), "text").String() != "안녕하세요" {
					t.Fatalf("calls=%d body=%s", calls, response.Body.String())
				}
			} else if calls != 0 {
				t.Fatalf("invalid request reached upstream %d times", calls)
			}
		})
	}
}

func TestXAITranscriptionRejectsOtherExecutionPaths(t *testing.T) {
	executor := NewXAIExecutor(&config.Config{})
	opts := coreexecutor.Options{SourceFormat: sdktranslator.FromString(helps.XAITranscriptionFormat)}
	if _, err := executor.ExecuteStream(context.Background(), nil, coreexecutor.Request{}, opts); err == nil {
		t.Fatal("stream accepted")
	}
	if _, err := executor.CountTokens(context.Background(), nil, coreexecutor.Request{}, opts); err == nil {
		t.Fatal("count accepted")
	}
	handler := handlers.NewBaseAPIHandlers(&sdkconfig.SDKConfig{}, coreauth.NewManager(nil, nil, nil))
	for _, protocol := range []string{"openai", "openai-response", "claude", "gemini"} {
		_, _, err := handler.ExecuteWithAuthManager(context.Background(), protocol, helps.XAITranscriptionModel, []byte(`{}`), "")
		if err == nil || err.StatusCode != 400 || !strings.Contains(err.Error.Error(), "/v1/audio/transcriptions") {
			t.Fatalf("protocol=%s error=%+v", protocol, err)
		}
	}
}
