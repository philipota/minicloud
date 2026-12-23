package main

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// AzureServiceBusQueue mirrors the Service Bus queue management projection
// exposed by the MiniCloud Azure-compatible HTTP handler.
type AzureServiceBusQueue struct {
	Name                             string `json:"name"`
	Namespace                        string `json:"namespace,omitempty"`
	Status                           string `json:"status,omitempty"`
	LockDuration                     string `json:"lockDuration,omitempty"`
	MaxSizeInMegabytes               int    `json:"maxSizeInMegabytes,omitempty"`
	RequiresDuplicateDetection       bool   `json:"requiresDuplicateDetection,omitempty"`
	RequiresSession                  bool   `json:"requiresSession,omitempty"`
	DeadLetteringOnMessageExpiration bool   `json:"deadLetteringOnMessageExpiration,omitempty"`
	EnablePartitioning               bool   `json:"enablePartitioning,omitempty"`
	MessageCount                     int64  `json:"messageCount,omitempty"`
	ETag                             string `json:"etag,omitempty"`
	CreatedAt                        string `json:"createdAt,omitempty"`
	UpdatedAt                        string `json:"updatedAt,omitempty"`
}

type AzureServiceBusTopic struct {
	Name               string `json:"name"`
	Namespace          string `json:"namespace,omitempty"`
	Status             string `json:"status,omitempty"`
	MaxSizeInMegabytes int    `json:"maxSizeInMegabytes,omitempty"`
	EnablePartitioning bool   `json:"enablePartitioning,omitempty"`
	PartitionCount     int    `json:"partitionCount,omitempty"`
	MessageCount       int64  `json:"messageCount,omitempty"`
	ETag               string `json:"etag,omitempty"`
	CreatedAt          string `json:"createdAt,omitempty"`
	UpdatedAt          string `json:"updatedAt,omitempty"`
}

type AzureServiceBusSubscription struct {
	Name                             string `json:"name"`
	Namespace                        string `json:"namespace,omitempty"`
	Topic                            string `json:"topic,omitempty"`
	Status                           string `json:"status,omitempty"`
	LockDuration                     string `json:"lockDuration,omitempty"`
	MaxDeliveryCount                 int    `json:"maxDeliveryCount,omitempty"`
	DeadLetteringOnMessageExpiration bool   `json:"deadLetteringOnMessageExpiration,omitempty"`
	DefaultMessageTimeToLive         string `json:"defaultMessageTimeToLive,omitempty"`
	MessageCount                     int64  `json:"messageCount,omitempty"`
	ETag                             string `json:"etag,omitempty"`
	CreatedAt                        string `json:"createdAt,omitempty"`
	UpdatedAt                        string `json:"updatedAt,omitempty"`
}

type AzureServiceBusMessage struct {
	MessageID      string            `json:"messageId,omitempty"`
	CorrelationID  string            `json:"correlationId,omitempty"`
	ContentType    string            `json:"contentType,omitempty"`
	Body           string            `json:"body"`
	Properties     map[string]string `json:"properties,omitempty"`
	EnqueuedTime   string            `json:"enqueuedTime,omitempty"`
	SequenceNumber int64             `json:"sequenceNumber,omitempty"`
	DeliveryCount  int               `json:"deliveryCount,omitempty"`
	LockToken      string            `json:"lockToken,omitempty"`
	LockedUntil    string            `json:"lockedUntil,omitempty"`
}

func azureServiceBusPath(namespace, rest string) string {
	return "/api/v1/azure/servicebus/" + url.PathEscape(namespace) + rest
}

func azureServiceBusQueuePath(namespace, queue string) string {
	return azureServiceBusPath(namespace, "/queues/"+url.PathEscape(queue))
}

func azureServiceBusTopicPath(namespace, topic string) string {
	return azureServiceBusPath(namespace, "/topics/"+url.PathEscape(topic))
}

func azureServiceBusSubscriptionPath(namespace, topic, subscription string) string {
	return azureServiceBusTopicPath(namespace, topic) + "/subscriptions/" + url.PathEscape(subscription)
}

type azurePage[T any] struct {
	Value    []T    `json:"value"`
	NextLink string `json:"nextLink"`
}

func listAzurePages[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	var out []T
	next := path
	for page := 0; next != "" && page < 100; page++ {
		var raw azurePage[T]
		if _, _, err := c.do(ctx, http.MethodGet, next, nil, nil, &raw); err != nil {
			return nil, err
		}
		out = append(out, raw.Value...)
		next = raw.NextLink
		if next != "" && strings.HasPrefix(next, c.endpoint) {
			next = strings.TrimPrefix(next, c.endpoint)
		}
		if next != "" && !strings.HasPrefix(next, "/") {
			next = "/" + next
		}
	}
	return out, nil
}

func azureListQuery(top int) string {
	if top <= 0 {
		return ""
	}
	return "?$top=" + strconv.Itoa(top)
}

func (c *Client) ListServiceBusQueues(ctx context.Context, namespace string, top int) ([]AzureServiceBusQueue, error) {
	return listAzurePages[AzureServiceBusQueue](ctx, c, azureServiceBusPath(namespace, "/queues"+azureListQuery(top)))
}

func (c *Client) GetServiceBusQueue(ctx context.Context, namespace, name string) (AzureServiceBusQueue, error) {
	var out AzureServiceBusQueue
	_, _, err := c.do(ctx, http.MethodGet, azureServiceBusQueuePath(namespace, name), nil, nil, &out)
	return out, err
}

func (c *Client) PutServiceBusQueue(ctx context.Context, namespace string, info AzureServiceBusQueue) (AzureServiceBusQueue, error) {
	var out AzureServiceBusQueue
	_, _, err := c.do(ctx, http.MethodPut, azureServiceBusQueuePath(namespace, info.Name), info, nil, &out)
	return out, err
}

func (c *Client) DeleteServiceBusQueue(ctx context.Context, namespace, name string) error {
	_, _, err := c.do(ctx, http.MethodDelete, azureServiceBusQueuePath(namespace, name), nil, nil, nil)
	return err
}

func (c *Client) ListServiceBusTopics(ctx context.Context, namespace string, top int) ([]AzureServiceBusTopic, error) {
	return listAzurePages[AzureServiceBusTopic](ctx, c, azureServiceBusPath(namespace, "/topics"+azureListQuery(top)))
}

func (c *Client) GetServiceBusTopic(ctx context.Context, namespace, name string) (AzureServiceBusTopic, error) {
	var out AzureServiceBusTopic
	_, _, err := c.do(ctx, http.MethodGet, azureServiceBusTopicPath(namespace, name), nil, nil, &out)
	return out, err
}

func (c *Client) PutServiceBusTopic(ctx context.Context, namespace string, info AzureServiceBusTopic) (AzureServiceBusTopic, error) {
	var out AzureServiceBusTopic
	_, _, err := c.do(ctx, http.MethodPut, azureServiceBusTopicPath(namespace, info.Name), info, nil, &out)
	return out, err
}

func (c *Client) DeleteServiceBusTopic(ctx context.Context, namespace, name string) error {
	_, _, err := c.do(ctx, http.MethodDelete, azureServiceBusTopicPath(namespace, name), nil, nil, nil)
	return err
}

func (c *Client) ListServiceBusSubscriptions(ctx context.Context, namespace, topic string, top int) ([]AzureServiceBusSubscription, error) {
	return listAzurePages[AzureServiceBusSubscription](ctx, c, azureServiceBusTopicPath(namespace, topic)+"/subscriptions"+azureListQuery(top))
}

func (c *Client) GetServiceBusSubscription(ctx context.Context, namespace, topic, name string) (AzureServiceBusSubscription, error) {
	var out AzureServiceBusSubscription
	_, _, err := c.do(ctx, http.MethodGet, azureServiceBusSubscriptionPath(namespace, topic, name), nil, nil, &out)
	return out, err
}

func (c *Client) PutServiceBusSubscription(ctx context.Context, namespace, topic string, info AzureServiceBusSubscription) (AzureServiceBusSubscription, error) {
	var out AzureServiceBusSubscription
	_, _, err := c.do(ctx, http.MethodPut, azureServiceBusSubscriptionPath(namespace, topic, info.Name), info, nil, &out)
	return out, err
}

func (c *Client) DeleteServiceBusSubscription(ctx context.Context, namespace, topic, name string) error {
	_, _, err := c.do(ctx, http.MethodDelete, azureServiceBusSubscriptionPath(namespace, topic, name), nil, nil, nil)
	return err
}

func (c *Client) SendServiceBusQueueMessage(ctx context.Context, namespace, queue string, msg AzureServiceBusMessage) (AzureServiceBusMessage, error) {
	var out AzureServiceBusMessage
	_, _, err := c.do(ctx, http.MethodPost, azureServiceBusQueuePath(namespace, queue)+"/messages", msg, nil, &out)
	return out, err
}

func (c *Client) PublishServiceBusTopicMessage(ctx context.Context, namespace, topic string, msg AzureServiceBusMessage) (AzureServiceBusMessage, error) {
	var out AzureServiceBusMessage
	_, _, err := c.do(ctx, http.MethodPost, azureServiceBusTopicPath(namespace, topic)+"/messages", msg, nil, &out)
	return out, err
}

func (c *Client) ReceiveServiceBusQueueMessages(ctx context.Context, namespace, queue string, maxMessages int, peek bool) ([]AzureServiceBusMessage, error) {
	path := azureServiceBusQueuePath(namespace, queue) + "/messages"
	query := url.Values{}
	if maxMessages > 0 {
		query.Set("maxMessages", strconv.Itoa(maxMessages))
	}
	if peek {
		query.Set("peek", "true")
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	var out struct {
		Messages []AzureServiceBusMessage `json:"messages"`
	}
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out.Messages, err
}

func (c *Client) ReceiveServiceBusSubscriptionMessages(ctx context.Context, namespace, topic, subscription string, maxMessages int, peek bool) ([]AzureServiceBusMessage, error) {
	path := azureServiceBusSubscriptionPath(namespace, topic, subscription) + "/messages"
	query := url.Values{}
	if maxMessages > 0 {
		query.Set("maxMessages", strconv.Itoa(maxMessages))
	}
	if peek {
		query.Set("peek", "true")
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	var out struct {
		Messages []AzureServiceBusMessage `json:"messages"`
	}
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out.Messages, err
}

func (c *Client) SettleServiceBusQueueMessage(ctx context.Context, namespace, queue, lockToken, action, deadLetterReason string) error {
	body := map[string]any{}
	if strings.TrimSpace(deadLetterReason) != "" {
		body["deadLetterReason"] = deadLetterReason
	}
	path := azureServiceBusQueuePath(namespace, queue) + "/messages/" + url.PathEscape(lockToken) + "/" + url.PathEscape(action)
	_, _, err := c.do(ctx, http.MethodPost, path, body, nil, nil)
	return err
}

func (c *Client) SettleServiceBusSubscriptionMessage(ctx context.Context, namespace, topic, subscription, lockToken, action, deadLetterReason string) error {
	body := map[string]any{}
	if strings.TrimSpace(deadLetterReason) != "" {
		body["deadLetterReason"] = deadLetterReason
	}
	path := azureServiceBusSubscriptionPath(namespace, topic, subscription) + "/messages/" + url.PathEscape(lockToken) + "/" + url.PathEscape(action)
	_, _, err := c.do(ctx, http.MethodPost, path, body, nil, nil)
	return err
}

// AzureDNSZone mirrors an Azure DNS zone management response.
type AzureDNSZone struct {
	ID         string                 `json:"id,omitempty"`
	Name       string                 `json:"name"`
	Type       string                 `json:"type,omitempty"`
	Location   string                 `json:"location,omitempty"`
	Tags       map[string]string      `json:"tags,omitempty"`
	ETag       string                 `json:"etag,omitempty"`
	Properties AzureDNSZoneProperties `json:"properties"`
}

type AzureDNSZoneProperties struct {
	ZoneType           string   `json:"zoneType,omitempty"`
	NameServers        []string `json:"nameServers,omitempty"`
	NumberOfRecordSets int64    `json:"numberOfRecordSets,omitempty"`
}

type AzureDNSZonePatch struct {
	Tags map[string]string `json:"tags,omitempty"`
}

// AzureDNSRecordSet mirrors an Azure DNS record set management response.
type AzureDNSRecordSet struct {
	ID         string                      `json:"id,omitempty"`
	Name       string                      `json:"name"`
	Type       string                      `json:"type,omitempty"`
	ETag       string                      `json:"etag,omitempty"`
	Properties AzureDNSRecordSetProperties `json:"properties"`
}

type AzureDNSRecordSetProperties struct {
	TTL               *int64              `json:"TTL,omitempty"`
	Metadata          map[string]string   `json:"metadata,omitempty"`
	ARecords          []map[string]string `json:"ARecords,omitempty"`
	AAAARecords       []map[string]string `json:"AAAARecords,omitempty"`
	CNAMERecord       map[string]string   `json:"CNAMERecord,omitempty"`
	MXRecords         []map[string]any    `json:"MXRecords,omitempty"`
	NSRecords         []map[string]string `json:"NSRecords,omitempty"`
	PTRRecords        []map[string]string `json:"PTRRecords,omitempty"`
	SOARecord         map[string]any      `json:"SOARecord,omitempty"`
	SRVRecords        []map[string]any    `json:"SRVRecords,omitempty"`
	TXTRecords        []map[string]any    `json:"TXTRecords,omitempty"`
	CAARecords        []map[string]any    `json:"CaaRecords,omitempty"`
	ProvisioningState string              `json:"provisioningState,omitempty"`
}

func azureDNSPath(subscription, group, suffix string) string {
	return "/api/v1/azure/dns/subscriptions/" + url.PathEscape(subscription) +
		"/resourceGroups/" + url.PathEscape(group) +
		"/providers/Microsoft.Network/dnsZones" + suffix
}

func azureDNSVersionQuery(apiVersion string) string {
	if strings.TrimSpace(apiVersion) == "" {
		apiVersion = "2023-07-01"
	}
	return "api-version=" + url.QueryEscape(apiVersion)
}

func azureDNSPathWithQuery(subscription, group, suffix, apiVersion string) string {
	path := azureDNSPath(subscription, group, suffix)
	if strings.Contains(path, "?") {
		return path + "&" + azureDNSVersionQuery(apiVersion)
	}
	return path + "?" + azureDNSVersionQuery(apiVersion)
}

func (c *Client) ListAzureDNSZones(ctx context.Context, subscription, group, apiVersion string) ([]AzureDNSZone, error) {
	path := azureDNSPathWithQuery(subscription, group, "", apiVersion)
	return listAzurePages[AzureDNSZone](ctx, c, path)
}

func (c *Client) GetAzureDNSZone(ctx context.Context, subscription, group, name, apiVersion string) (AzureDNSZone, error) {
	var out AzureDNSZone
	path := azureDNSPathWithQuery(subscription, group, "/"+url.PathEscape(name), apiVersion)
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out, err
}

func (c *Client) PutAzureDNSZone(ctx context.Context, subscription, group string, zone AzureDNSZone, apiVersion, etag string) (AzureDNSZone, error) {
	var out AzureDNSZone
	headers := map[string]string{}
	if strings.TrimSpace(etag) != "" {
		headers["If-Match"] = formatAzureETag(etag)
	}
	path := azureDNSPathWithQuery(subscription, group, "/"+url.PathEscape(zone.Name), apiVersion)
	body := map[string]any{"location": zone.Location, "tags": zone.Tags}
	_, _, err := c.do(ctx, http.MethodPut, path, body, headers, &out)
	return out, err
}

func (c *Client) PatchAzureDNSZone(ctx context.Context, subscription, group, name string, patch AzureDNSZonePatch, apiVersion, etag string) (AzureDNSZone, error) {
	var out AzureDNSZone
	headers := map[string]string{}
	if strings.TrimSpace(etag) != "" {
		headers["If-Match"] = formatAzureETag(etag)
	}
	path := azureDNSPathWithQuery(subscription, group, "/"+url.PathEscape(name), apiVersion)
	_, _, err := c.do(ctx, http.MethodPatch, path, patch, headers, &out)
	return out, err
}

func (c *Client) DeleteAzureDNSZone(ctx context.Context, subscription, group, name, apiVersion, etag string) error {
	headers := map[string]string{}
	if strings.TrimSpace(etag) != "" {
		headers["If-Match"] = formatAzureETag(etag)
	}
	path := azureDNSPathWithQuery(subscription, group, "/"+url.PathEscape(name), apiVersion)
	_, _, err := c.do(ctx, http.MethodDelete, path, nil, headers, nil)
	return err
}

func azureDNSRecordPath(subscription, group, zone, recordType, recordName string) string {
	suffix := "/" + url.PathEscape(zone) + "/" + url.PathEscape(strings.ToUpper(strings.TrimSpace(recordType)))
	if strings.TrimSpace(recordName) != "" {
		suffix += "/" + url.PathEscape(recordName)
	}
	return "/subscriptions/" + url.PathEscape(subscription) + "/resourceGroups/" + url.PathEscape(group) +
		"/providers/Microsoft.Network/dnsZones" + suffix
}

func (c *Client) ListAzureDNSRecordSets(ctx context.Context, subscription, group, zone, recordType, apiVersion string) ([]AzureDNSRecordSet, error) {
	route := azureDNSRecordPath(subscription, group, zone, "", "")
	route = strings.TrimSuffix(route, "/") + "/recordsets"
	path := "/api/v1/azure/dns" + route + "?" + azureDNSVersionQuery(apiVersion)
	return listAzurePages[AzureDNSRecordSet](ctx, c, path)
}

func (c *Client) GetAzureDNSRecordSet(ctx context.Context, subscription, group, zone, recordType, name, apiVersion string) (AzureDNSRecordSet, error) {
	var out AzureDNSRecordSet
	path := "/api/v1/azure/dns" + azureDNSRecordPath(subscription, group, zone, recordType, name) + "?" + azureDNSVersionQuery(apiVersion)
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out, err
}

func (c *Client) PutAzureDNSRecordSet(ctx context.Context, subscription, group, zone string, record AzureDNSRecordSet, apiVersion, etag string) (AzureDNSRecordSet, error) {
	var out AzureDNSRecordSet
	headers := map[string]string{}
	if strings.TrimSpace(etag) != "" {
		headers["If-Match"] = formatAzureETag(etag)
	}
	path := "/api/v1/azure/dns" + azureDNSRecordPath(subscription, group, zone, record.Type, record.Name) + "?" + azureDNSVersionQuery(apiVersion)
	body := map[string]any{"properties": record.Properties}
	_, _, err := c.do(ctx, http.MethodPut, path, body, headers, &out)
	return out, err
}

func (c *Client) PatchAzureDNSRecordSet(ctx context.Context, subscription, group, zone, recordType, name string, props AzureDNSRecordSetProperties, apiVersion, etag string) (AzureDNSRecordSet, error) {
	var out AzureDNSRecordSet
	headers := map[string]string{}
	if strings.TrimSpace(etag) != "" {
		headers["If-Match"] = formatAzureETag(etag)
	}
	path := "/api/v1/azure/dns" + azureDNSRecordPath(subscription, group, zone, recordType, name) + "?" + azureDNSVersionQuery(apiVersion)
	body := map[string]any{"properties": props}
	_, _, err := c.do(ctx, http.MethodPatch, path, body, headers, &out)
	return out, err
}

func (c *Client) DeleteAzureDNSRecordSet(ctx context.Context, subscription, group, zone, recordType, name, apiVersion, etag string) error {
	headers := map[string]string{}
	if strings.TrimSpace(etag) != "" {
		headers["If-Match"] = formatAzureETag(etag)
	}
	path := "/api/v1/azure/dns" + azureDNSRecordPath(subscription, group, zone, recordType, name) + "?" + azureDNSVersionQuery(apiVersion)
	_, _, err := c.do(ctx, http.MethodDelete, path, nil, headers, nil)
	return err
}

func formatAzureETag(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, `"`) && strings.HasSuffix(trimmed, `"`) {
		return trimmed
	}
	return `"` + strings.Trim(trimmed, `"`) + `"`
}
