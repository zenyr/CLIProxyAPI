package pluginhost

import (
	"context"
	"testing"
	"time"

	"github.com/MoeForge/moego/json"
)

func TestHTTPOperationWaitCancellation(t *testing.T) {
	for _, mode := range []string{"request", "unload", "explicit"} {
		t.Run(mode, func(t *testing.T) {
			host := New()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			instance := &hostCallbackInstance{}
			callback, closeScope := host.openCallbackContextForPluginInstance(ctx, "artifact", instance)
			defer closeScope()
			caller := withHostCallbackIdentity(context.Background(), "artifact", instance)
			operation, err := host.openHostHTTPOperation(caller, callback)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(rpcHostHTTPCancelRequest{HostCallbackID: callback, OperationID: operation})
			done := make(chan struct{})
			go func() { defer close(done); _, _ = host.callHostHTTPOperationWait(caller, raw) }()
			switch mode {
			case "request":
				cancel()
			case "unload":
				host.closeHostHTTPCallbackInstance("artifact", instance)
			case "explicit":
				host.httpOperations.cancel("artifact", instance, operation)
			}
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("wait survived cancellation")
			}
			host.httpOperations.mu.Lock()
			remaining := len(host.httpOperations.operations)
			host.httpOperations.mu.Unlock()
			if remaining != 0 {
				t.Fatalf("leaked %d operations", remaining)
			}
		})
	}
}

func TestHTTPOperationWaitRejectsOtherInstance(t *testing.T) {
	host := New()
	original := &hostCallbackInstance{}
	callback, closeScope := host.openCallbackContextForPluginInstance(context.Background(), "artifact", original)
	defer closeScope()
	caller := withHostCallbackIdentity(context.Background(), "artifact", original)
	operation, err := host.openHostHTTPOperation(caller, callback)
	if err != nil {
		t.Fatal(err)
	}
	defer host.httpOperations.cancel("artifact", original, operation)
	raw, _ := json.Marshal(rpcHostHTTPCancelRequest{HostCallbackID: callback, OperationID: operation})
	_, err = host.callHostHTTPOperationWait(withHostCallbackIdentity(context.Background(), "artifact", &hostCallbackInstance{}), raw)
	if err == nil {
		t.Fatal("other instance claimed cancellation operation")
	}
}

func TestHTTPOperationWaitRejectsWhitespaceIDs(t *testing.T) {
	for _, payload := range []string{`{"operation_id":" ","host_callback_id":" "}`, `{"operation_id":"1","host_callback_id":"\t"}`, `{"operation_id":"\n","host_callback_id":"1"}`} {
		if _, err := New().callHostHTTPOperationWait(context.Background(), []byte(payload)); err == nil {
			t.Fatal("whitespace ID accepted")
		}
	}
}
