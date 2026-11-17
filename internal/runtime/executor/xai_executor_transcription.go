package executor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/runtime/executor/helps"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	log "github.com/sirupsen/logrus"
)

func (e *XAIExecutor) executeTranscription(ctx context.Context, auth *cliproxyauth.Auth, req cliproxyexecutor.Request, opts cliproxyexecutor.Options) (resp cliproxyexecutor.Response, err error) {
	reporter := helps.NewExecutorUsageReporter(ctx, e, req.Model, auth)
	defer reporter.TrackFailure(ctx, &err)
	if !ojson.ValidBytes(req.Payload) {
		return resp, statusErr{code: http.StatusBadRequest, msg: "invalid transcription payload"}
	}
	token, _ := xaiCreds(auth)
	requestURL := strings.TrimSuffix(xaiCompactBaseURL(auth), "/") + "/stt"
	doc := ojson.NewDoc(req.Payload)
	finalize := helps.NewPayloadFinalizer(e.cfg, e.Identifier(), req.Model, "openai", "", req.Payload, req, opts, auth)
	helps.FinalizePayloadDoc(helps.WithPayloadFinalizer(ctx, finalize), doc)
	payload, contentType, errFrame := helps.EncodeXAITranscription(doc)
	if errFrame != nil {
		return resp, statusErr{code: http.StatusBadRequest, msg: fmt.Sprintf("invalid transcription payload: %v", errFrame)}
	}
	httpReq, errRequest := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, bytes.NewReader(payload))
	if errRequest != nil {
		return resp, errRequest
	}
	applyXAIHeaders(httpReq, auth, token, false, "", opts.Headers)
	httpReq.Header.Set("Content-Type", contentType)
	e.recordXAIRequest(ctx, auth, requestURL, httpReq.Header.Clone(), payload)
	client := reporter.TrackHTTPClient(helps.NewProxyAwareHTTPClient(ctx, e.cfg, auth, 0))
	httpResp, errDo := client.Do(httpReq)
	if errDo != nil {
		helps.RecordAPIResponseError(ctx, e.cfg, errDo)
		return resp, errDo
	}
	defer func() {
		if errClose := httpResp.Body.Close(); errClose != nil {
			log.Errorf("xai transcription: close response body: %v", errClose)
		}
	}()
	helps.RecordAPIResponseMetadata(ctx, e.cfg, httpResp.StatusCode, httpResp.Header.Clone())
	data, errRead := io.ReadAll(httpResp.Body)
	helps.AppendAPIResponseChunk(ctx, e.cfg, data)
	if errRead != nil {
		helps.RecordAPIResponseError(ctx, e.cfg, errRead)
		return resp, errRead
	}
	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return resp, xaiSpeechStatusErr(httpResp.StatusCode, data)
	}
	reporter.Publish(ctx, helps.ParseOpenAIUsage(data))
	return cliproxyexecutor.Response{Payload: data, Headers: httpResp.Header.Clone()}, nil
}
