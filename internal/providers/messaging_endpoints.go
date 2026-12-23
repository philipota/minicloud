package providers

import (
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/messagingendpoint"
)

// MessagingEndpointsFromResource projects the homogeneous AMQP/JMS/MQTT5/HTTP
// management endpoints of a messaging/broker resource. It is additive with
// respect to the legacy host/port outputs and never reads secret references.
func MessagingEndpointsFromResource(r domain.Resource) ([]messagingendpoint.Endpoint, error) {
	return messagingendpoint.EndpointsFromResource(r)
}

// MessagingEndpointOutputs merges additive multi-protocol endpoint fields into
// a messaging/broker resource output map. Existing host/port/internalHost/
// internalPort/internalUrl values are preserved untouched so host clients keep
// working; only endpoints, protocolEndpoints, endpointProtocols and
// endpointUrls are added.
func MessagingEndpointOutputs(r domain.Resource, outputs map[string]any) (map[string]any, error) {
	merged := copyOutputs(outputs)
	for _, key := range []string{"host", "port", "internalHost", "internalPort", "internalUrl"} {
		if _, ok := merged[key]; ok {
			continue
		}
		if value, ok := r.Outputs[key]; ok {
			merged[key] = value
		}
	}
	resource := r
	resource.Outputs = merged
	endpoints, err := MessagingEndpointsFromResource(resource)
	if err != nil {
		return nil, err
	}
	return messagingendpoint.AdditiveEndpointOutputs(merged, endpoints), nil
}

// Endpoints returns the multi-protocol endpoints for a messaging resource.
func (p *messagingProvider) Endpoints(r domain.Resource) ([]messagingendpoint.Endpoint, error) {
	return MessagingEndpointsFromResource(r)
}
