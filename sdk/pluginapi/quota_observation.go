package pluginapi

// HostQuotaObserveRequest selects a credential without exposing its secret material.
type HostQuotaObserveRequest struct {
	AuthIndex string `json:"auth_index"`
}

// HostQuotaObserveResponse contains the selected provider's normalized observation.
type HostQuotaObserveResponse struct {
	Handled bool               `json:"handled"`
	Quota   QuotaFetchResponse `json:"quota"`
}
