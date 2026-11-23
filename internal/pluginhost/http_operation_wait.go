package pluginhost

import (
	"context"
	"fmt"

	"github.com/MoeForge/moego/json"
)

func (h *Host) callHostHTTPOperationWait(ctx context.Context, raw []byte) ([]byte, error) {
	var req rpcHostHTTPCancelRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("decode HTTP operation wait: %w", err)
	}
	if req.OperationID == "" || req.HostCallbackID == "" {
		return nil, fmt.Errorf("operation and callback IDs are required")
	}
	operation, err := h.acquireHostHTTPOperation(ctx, req.HostCallbackID, req.OperationID)
	if err != nil {
		return nil, err
	}
	defer operation.finish()
	<-operation.ctx.Done()
	return marshalRPCResult(struct{}{})
}
