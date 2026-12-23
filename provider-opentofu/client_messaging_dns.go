package main

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// MessagingQueue mirrors the queue management projection exposed by the
// MiniCloud messaging HTTP handler.
type MessagingQueue struct {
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

type MessagingTopic struct {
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

type MessagingSubscription struct {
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

type MessagingMessage struct {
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

func messagingBrokerPath(namespace, rest string) string {
	return "/api/v1/messaging/" + url.PathEscape(namespace) + rest
}

func messagingBrokerQueuePath(namespace, queue string) string {
	return messagingBrokerPath(namespace, "/queues/"+url.PathEscape(queue))
}

func messagingBrokerTopicPath(namespace, topic string) string {
	return messagingBrokerPath(namespace, "/topics/"+url.PathEscape(topic))
}

func messagingBrokerSubscriptionPath(namespace, topic, subscription string) string {
	return messagingBrokerTopicPath(namespace, topic) + "/subscriptions/" + url.PathEscape(subscription)
}

type apiPage[T any] struct {
	Value    []T    `json:"value"`
	NextLink string `json:"nextLink"`
}

func listCloudPages[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	var out []T
	next := path
	for page := 0; next != "" && page < 100; page++ {
		var raw apiPage[T]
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

func cloudListQuery(top int) string {
	if top <= 0 {
		return ""
	}
	return "?$top=" + strconv.Itoa(top)
}

func (c *Client) ListMessagingQueues(ctx context.Context, namespace string, top int) ([]MessagingQueue, error) {
	return listCloudPages[MessagingQueue](ctx, c, messagingBrokerPath(namespace, "/queues"+cloudListQuery(top)))
}

func (c *Client) GetMessagingQueue(ctx context.Context, namespace, name string) (MessagingQueue, error) {
	var out MessagingQueue
	_, _, err := c.do(ctx, http.MethodGet, messagingBrokerQueuePath(namespace, name), nil, nil, &out)
	return out, err
}

func (c *Client) PutMessagingQueue(ctx context.Context, namespace string, info MessagingQueue) (MessagingQueue, error) {
	var out MessagingQueue
	_, _, err := c.do(ctx, http.MethodPut, messagingBrokerQueuePath(namespace, info.Name), info, nil, &out)
	return out, err
}

func (c *Client) DeleteMessagingQueue(ctx context.Context, namespace, name string) error {
	_, _, err := c.do(ctx, http.MethodDelete, messagingBrokerQueuePath(namespace, name), nil, nil, nil)
	return err
}

func (c *Client) ListMessagingTopics(ctx context.Context, namespace string, top int) ([]MessagingTopic, error) {
	return listCloudPages[MessagingTopic](ctx, c, messagingBrokerPath(namespace, "/topics"+cloudListQuery(top)))
}

func (c *Client) GetMessagingTopic(ctx context.Context, namespace, name string) (MessagingTopic, error) {
	var out MessagingTopic
	_, _, err := c.do(ctx, http.MethodGet, messagingBrokerTopicPath(namespace, name), nil, nil, &out)
	return out, err
}

func (c *Client) PutMessagingTopic(ctx context.Context, namespace string, info MessagingTopic) (MessagingTopic, error) {
	var out MessagingTopic
	_, _, err := c.do(ctx, http.MethodPut, messagingBrokerTopicPath(namespace, info.Name), info, nil, &out)
	return out, err
}

func (c *Client) DeleteMessagingTopic(ctx context.Context, namespace, name string) error {
	_, _, err := c.do(ctx, http.MethodDelete, messagingBrokerTopicPath(namespace, name), nil, nil, nil)
	return err
}

func (c *Client) ListMessagingSubscriptions(ctx context.Context, namespace, topic string, top int) ([]MessagingSubscription, error) {
	return listCloudPages[MessagingSubscription](ctx, c, messagingBrokerTopicPath(namespace, topic)+"/subscriptions"+cloudListQuery(top))
}

func (c *Client) GetMessagingSubscription(ctx context.Context, namespace, topic, name string) (MessagingSubscription, error) {
	var out MessagingSubscription
	_, _, err := c.do(ctx, http.MethodGet, messagingBrokerSubscriptionPath(namespace, topic, name), nil, nil, &out)
	return out, err
}

func (c *Client) PutMessagingSubscription(ctx context.Context, namespace, topic string, info MessagingSubscription) (MessagingSubscription, error) {
	var out MessagingSubscription
	_, _, err := c.do(ctx, http.MethodPut, messagingBrokerSubscriptionPath(namespace, topic, info.Name), info, nil, &out)
	return out, err
}

func (c *Client) DeleteMessagingSubscription(ctx context.Context, namespace, topic, name string) error {
	_, _, err := c.do(ctx, http.MethodDelete, messagingBrokerSubscriptionPath(namespace, topic, name), nil, nil, nil)
	return err
}

func (c *Client) SendMessagingQueueMessage(ctx context.Context, namespace, queue string, msg MessagingMessage) (MessagingMessage, error) {
	var out MessagingMessage
	_, _, err := c.do(ctx, http.MethodPost, messagingBrokerQueuePath(namespace, queue)+"/messages", msg, nil, &out)
	return out, err
}

func (c *Client) PublishMessagingTopicMessage(ctx context.Context, namespace, topic string, msg MessagingMessage) (MessagingMessage, error) {
	var out MessagingMessage
	_, _, err := c.do(ctx, http.MethodPost, messagingBrokerTopicPath(namespace, topic)+"/messages", msg, nil, &out)
	return out, err
}

func (c *Client) ReceiveMessagingQueueMessages(ctx context.Context, namespace, queue string, maxMessages int, peek bool) ([]MessagingMessage, error) {
	path := messagingBrokerQueuePath(namespace, queue) + "/messages"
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
		Messages []MessagingMessage `json:"messages"`
	}
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out.Messages, err
}

func (c *Client) ReceiveMessagingSubscriptionMessages(ctx context.Context, namespace, topic, subscription string, maxMessages int, peek bool) ([]MessagingMessage, error) {
	path := messagingBrokerSubscriptionPath(namespace, topic, subscription) + "/messages"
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
		Messages []MessagingMessage `json:"messages"`
	}
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out.Messages, err
}

func (c *Client) SettleMessagingQueueMessage(ctx context.Context, namespace, queue, lockToken, action, deadLetterReason string) error {
	body := map[string]any{}
	if strings.TrimSpace(deadLetterReason) != "" {
		body["deadLetterReason"] = deadLetterReason
	}
	path := messagingBrokerQueuePath(namespace, queue) + "/messages/" + url.PathEscape(lockToken) + "/" + url.PathEscape(action)
	_, _, err := c.do(ctx, http.MethodPost, path, body, nil, nil)
	return err
}

func (c *Client) SettleMessagingSubscriptionMessage(ctx context.Context, namespace, topic, subscription, lockToken, action, deadLetterReason string) error {
	body := map[string]any{}
	if strings.TrimSpace(deadLetterReason) != "" {
		body["deadLetterReason"] = deadLetterReason
	}
	path := messagingBrokerSubscriptionPath(namespace, topic, subscription) + "/messages/" + url.PathEscape(lockToken) + "/" + url.PathEscape(action)
	_, _, err := c.do(ctx, http.MethodPost, path, body, nil, nil)
	return err
}

// DNSZone mirrors an Cloud DNS zone management response.
type DNSZone struct {
	ID         string            `json:"id,omitempty"`
	Name       string            `json:"name"`
	Type       string            `json:"type,omitempty"`
	Location   string            `json:"location,omitempty"`
	Tags       map[string]string `json:"tags,omitempty"`
	ETag       string            `json:"etag,omitempty"`
	Properties DNSZoneProperties `json:"properties"`
}

type DNSZoneProperties struct {
	ZoneType           string   `json:"zoneType,omitempty"`
	NameServers        []string `json:"nameServers,omitempty"`
	NumberOfRecordSets int64    `json:"numberOfRecordSets,omitempty"`
}

type DNSZonePatch struct {
	Tags map[string]string `json:"tags,omitempty"`
}

// DNSRecordSet mirrors an Cloud DNS record set management response.
type DNSRecordSet struct {
	ID         string                 `json:"id,omitempty"`
	Name       string                 `json:"name"`
	Type       string                 `json:"type,omitempty"`
	ETag       string                 `json:"etag,omitempty"`
	Properties DNSRecordSetProperties `json:"properties"`
}

type DNSRecordSetProperties struct {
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

func dnsPath(subscription, group, suffix string) string {
	return "/api/v1/dns/zones/subscriptions/" + url.PathEscape(subscription) +
		"/resourceGroups/" + url.PathEscape(group) +
		"/providers/Microsoft.Network/dnsZones" + suffix
}

func dnsVersionQuery(apiVersion string) string {
	if strings.TrimSpace(apiVersion) == "" {
		apiVersion = "2023-07-01"
	}
	return "api-version=" + url.QueryEscape(apiVersion)
}

func dnsPathWithQuery(subscription, group, suffix, apiVersion string) string {
	path := dnsPath(subscription, group, suffix)
	if strings.Contains(path, "?") {
		return path + "&" + dnsVersionQuery(apiVersion)
	}
	return path + "?" + dnsVersionQuery(apiVersion)
}

func (c *Client) ListDNSZones(ctx context.Context, subscription, group, apiVersion string) ([]DNSZone, error) {
	path := dnsPathWithQuery(subscription, group, "", apiVersion)
	return listCloudPages[DNSZone](ctx, c, path)
}

func (c *Client) GetDNSZone(ctx context.Context, subscription, group, name, apiVersion string) (DNSZone, error) {
	var out DNSZone
	path := dnsPathWithQuery(subscription, group, "/"+url.PathEscape(name), apiVersion)
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out, err
}

func (c *Client) PutDNSZone(ctx context.Context, subscription, group string, zone DNSZone, apiVersion, etag string) (DNSZone, error) {
	var out DNSZone
	headers := map[string]string{}
	if strings.TrimSpace(etag) != "" {
		headers["If-Match"] = formatCloudETag(etag)
	}
	path := dnsPathWithQuery(subscription, group, "/"+url.PathEscape(zone.Name), apiVersion)
	body := map[string]any{"location": zone.Location, "tags": zone.Tags}
	_, _, err := c.do(ctx, http.MethodPut, path, body, headers, &out)
	return out, err
}

func (c *Client) PatchDNSZone(ctx context.Context, subscription, group, name string, patch DNSZonePatch, apiVersion, etag string) (DNSZone, error) {
	var out DNSZone
	headers := map[string]string{}
	if strings.TrimSpace(etag) != "" {
		headers["If-Match"] = formatCloudETag(etag)
	}
	path := dnsPathWithQuery(subscription, group, "/"+url.PathEscape(name), apiVersion)
	_, _, err := c.do(ctx, http.MethodPatch, path, patch, headers, &out)
	return out, err
}

func (c *Client) DeleteDNSZone(ctx context.Context, subscription, group, name, apiVersion, etag string) error {
	headers := map[string]string{}
	if strings.TrimSpace(etag) != "" {
		headers["If-Match"] = formatCloudETag(etag)
	}
	path := dnsPathWithQuery(subscription, group, "/"+url.PathEscape(name), apiVersion)
	_, _, err := c.do(ctx, http.MethodDelete, path, nil, headers, nil)
	return err
}

func dnsRecordPath(subscription, group, zone, recordType, recordName string) string {
	suffix := "/" + url.PathEscape(zone) + "/" + url.PathEscape(strings.ToUpper(strings.TrimSpace(recordType)))
	if strings.TrimSpace(recordName) != "" {
		suffix += "/" + url.PathEscape(recordName)
	}
	return "/subscriptions/" + url.PathEscape(subscription) + "/resourceGroups/" + url.PathEscape(group) +
		"/providers/Microsoft.Network/dnsZones" + suffix
}

func (c *Client) ListDNSRecordSets(ctx context.Context, subscription, group, zone, recordType, apiVersion string) ([]DNSRecordSet, error) {
	route := dnsRecordPath(subscription, group, zone, "", "")
	route = strings.TrimSuffix(route, "/") + "/recordsets"
	path := "/api/v1/dns/zones" + route + "?" + dnsVersionQuery(apiVersion)
	return listCloudPages[DNSRecordSet](ctx, c, path)
}

func (c *Client) GetDNSRecordSet(ctx context.Context, subscription, group, zone, recordType, name, apiVersion string) (DNSRecordSet, error) {
	var out DNSRecordSet
	path := "/api/v1/dns/zones" + dnsRecordPath(subscription, group, zone, recordType, name) + "?" + dnsVersionQuery(apiVersion)
	_, _, err := c.do(ctx, http.MethodGet, path, nil, nil, &out)
	return out, err
}

func (c *Client) PutDNSRecordSet(ctx context.Context, subscription, group, zone string, record DNSRecordSet, apiVersion, etag string) (DNSRecordSet, error) {
	var out DNSRecordSet
	headers := map[string]string{}
	if strings.TrimSpace(etag) != "" {
		headers["If-Match"] = formatCloudETag(etag)
	}
	path := "/api/v1/dns/zones" + dnsRecordPath(subscription, group, zone, record.Type, record.Name) + "?" + dnsVersionQuery(apiVersion)
	body := map[string]any{"properties": record.Properties}
	_, _, err := c.do(ctx, http.MethodPut, path, body, headers, &out)
	return out, err
}

func (c *Client) PatchDNSRecordSet(ctx context.Context, subscription, group, zone, recordType, name string, props DNSRecordSetProperties, apiVersion, etag string) (DNSRecordSet, error) {
	var out DNSRecordSet
	headers := map[string]string{}
	if strings.TrimSpace(etag) != "" {
		headers["If-Match"] = formatCloudETag(etag)
	}
	path := "/api/v1/dns/zones" + dnsRecordPath(subscription, group, zone, recordType, name) + "?" + dnsVersionQuery(apiVersion)
	body := map[string]any{"properties": props}
	_, _, err := c.do(ctx, http.MethodPatch, path, body, headers, &out)
	return out, err
}

func (c *Client) DeleteDNSRecordSet(ctx context.Context, subscription, group, zone, recordType, name, apiVersion, etag string) error {
	headers := map[string]string{}
	if strings.TrimSpace(etag) != "" {
		headers["If-Match"] = formatCloudETag(etag)
	}
	path := "/api/v1/dns/zones" + dnsRecordPath(subscription, group, zone, recordType, name) + "?" + dnsVersionQuery(apiVersion)
	_, _, err := c.do(ctx, http.MethodDelete, path, nil, headers, nil)
	return err
}

func formatCloudETag(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, `"`) && strings.HasSuffix(trimmed, `"`) {
		return trimmed
	}
	return `"` + strings.Trim(trimmed, `"`) + `"`
}
