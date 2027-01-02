package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func mustJSONString(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func asListItems(v any) []any {
	m := asObject(v)
	if items, ok := m["items"].([]any); ok {
		return items
	}
	if items, ok := m["value"].([]any); ok {
		return items
	}
	return []any{}
}

func runPlatformSharedConfig(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: platform config list | get|set --service chat|meet|drive|vpn")
	}
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return errors.New("usage: platform config list")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, client.TenantPath("/shared-services/config"), nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asListItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{
				strField(item, "service"),
				strField(item, "enabled"),
				strField(item, "autoProvision"),
				strField(item, "maxParticipants"),
				strField(item, "defaultQuota"),
				strField(item, "endpoint"),
				strField(item, "version"),
				strField(item, "adapterConfigured"),
			})
		}
		return writeCommandOutput(env, globals, out, &Table{
			Columns: []string{"SERVICE", "ENABLED", "AUTO PROVISION", "MAX PARTICIPANTS", "DEFAULT QUOTA", "ENDPOINT", "VERSION", "ADAPTER"},
			Rows:    rows,
		})
	case "get":
		var service string
		if _, err := parseFlags(env, "platform config get", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&service, "service", "", "shared service id")
		}); err != nil {
			return err
		}
		service = strings.TrimSpace(service)
		if service == "" {
			return errors.New("--service requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, client.TenantPath("/shared-services/%s/config", esc(service)), nil, &out); err != nil {
			return err
		}
		rows := [][]string{{
			strField(out, "service"), strField(out, "enabled"), strField(out, "autoProvision"),
			strField(out, "maxParticipants"), strField(out, "defaultQuota"), strField(out, "endpoint"),
			strField(out, "version"), strField(out, "adapterConfigured"),
		}}
		return writeCommandOutput(env, globals, out, &Table{
			Columns: []string{"SERVICE", "ENABLED", "AUTO PROVISION", "MAX PARTICIPANTS", "DEFAULT QUOTA", "ENDPOINT", "VERSION", "ADAPTER"},
			Rows:    rows,
		})
	case "set":
		var service, endpoint, file string
		var enabled, autoProvision bool
		var maxParticipants, defaultQuota int
		var version int64
		rest, err := parseFlags(env, "platform config set", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&service, "service", "", "shared service id")
			fs.BoolVar(&enabled, "enabled", true, "enable service")
			fs.BoolVar(&autoProvision, "auto-provision", true, "auto provision accounts")
			fs.IntVar(&maxParticipants, "max-participants", 0, "max meeting participants")
			fs.IntVar(&defaultQuota, "default-quota", 0, "default personal quota")
			fs.StringVar(&endpoint, "endpoint", "", "public service endpoint")
			fs.StringVar(&file, "file", "", "JSON object merged into the service config")
			fs.Int64Var(&version, "version", 0, "expected configuration version (If-Match)")
		})
		if err != nil {
			return err
		}
		if len(rest) > 0 {
			return errors.New("arguments positionnels inattendus")
		}
		service = strings.TrimSpace(service)
		if service == "" {
			return errors.New("--service requis")
		}
		payload := map[string]any{}
		if strings.TrimSpace(file) != "" {
			input, err := readJSONFile(strings.TrimSpace(file))
			if err != nil {
				return err
			}
			obj, ok := input.(map[string]any)
			if !ok {
				return errors.New("--file doit contenir un objet JSON")
			}
			for k, v := range obj {
				payload[k] = v
			}
		}
		// Inspect explicit flags over the original args so omitted fields are not
		// overwritten with Go flag defaults.
		seen := map[string]bool{}
		for _, a := range args[1:] {
			name := strings.TrimLeft(strings.SplitN(a, "=", 2)[0], "-")
			if strings.HasPrefix(a, "-") {
				seen[name] = true
			}
		}
		if seen["enabled"] {
			payload["enabled"] = enabled
		}
		if seen["auto-provision"] || seen["auto_provision"] {
			payload["autoProvision"] = autoProvision
		}
		if seen["max-participants"] || seen["max_participants"] {
			payload["maxParticipants"] = maxParticipants
		}
		if seen["default-quota"] || seen["default_quota"] {
			payload["defaultQuota"] = defaultQuota
		}
		if seen["endpoint"] {
			payload["endpoint"] = endpoint
		}
		if len(payload) == 0 {
			return errors.New("aucun champ de configuration fourni")
		}
		headers := map[string]string{}
		if version > 0 {
			headers["If-Match"] = `"` + strconv.FormatInt(version, 10) + `"`
		}
		var out map[string]any
		if err := client.DoWithHeaders(ctx, http.MethodPut, client.TenantPath("/shared-services/%s/config", esc(service)), payload, headers, &out); err != nil {
			return err
		}
		rows := [][]string{{
			strField(out, "service"), strField(out, "enabled"), strField(out, "autoProvision"),
			strField(out, "maxParticipants"), strField(out, "defaultQuota"), strField(out, "endpoint"), strField(out, "version"),
		}}
		return writeCommandOutput(env, globals, out, &Table{
			Columns: []string{"SERVICE", "ENABLED", "AUTO PROVISION", "MAX PARTICIPANTS", "DEFAULT QUOTA", "ENDPOINT", "VERSION"},
			Rows:    rows,
		})
	default:
		return errors.New("sous-commande config inconnue")
	}
}

func runPlatformSharedResync(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	var service string
	rest, err := parseFlags(env, "platform resync", args, func(fs *flag.FlagSet) {
		fs.StringVar(&service, "service", "all", "shared service id or all")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		service = strings.TrimSpace(rest[0])
	}
	service = strings.TrimSpace(service)
	if service == "" {
		service = "all"
	}
	var out map[string]any
	path := ""
	if service == "all" {
		path = client.TenantPath("/shared-services/resync")
	} else {
		path = client.TenantPath("/shared-services/%s/accounts/resync", esc(service))
	}
	if err := client.Do(ctx, http.MethodPost, path, nil, &out); err != nil {
		return err
	}
	rows := [][]string{}
	if items, ok := out["items"].([]any); ok {
		for _, raw := range items {
			item := asObject(raw)
			rows = append(rows, []string{
				strField(item, "service"), strField(item, "status"),
				strField(item, "accounts"), strField(item, "synced"), strField(item, "failed"),
			})
		}
	} else {
		rows = append(rows, []string{
			strField(out, "service"), strField(out, "status"),
			strField(out, "accounts"), strField(out, "synced"), strField(out, "failed"),
		})
	}
	return writeCommandOutput(env, globals, out, &Table{
		Columns: []string{"SERVICE", "STATUS", "ACCOUNTS", "SYNCED", "FAILED"},
		Rows:    rows,
	})
}

func runMessaging(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: messaging token|queues|topics|subscriptions|messages ...")
	}
	switch args[0] {
	case "token":
		var operation, permission, namespace string
		if _, err := parseFlags(env, "messaging token", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&operation, "operation", "", "send|publish|receive|peek|complete|abandon|deadletter|manage")
			fs.StringVar(&permission, "permission", "", "resources/read|resources/write|resources/action")
			fs.StringVar(&namespace, "namespace", "", "namespace")
		}); err != nil {
			return err
		}
		body := map[string]any{}
		if operation != "" {
			body["operation"] = operation
		}
		if permission != "" {
			body["permission"] = permission
		}
		if namespace != "" {
			body["namespace"] = namespace
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, "/api/v1/messaging/token", body, &out); err != nil {
			return err
		}
		principal := asObject(out["principal"])
		rows := [][]string{{fmt.Sprintf("%v", out["authenticated"]), strField(principal, "principalId"), strField(principal, "kind"), strField(out, "operation"), strField(out, "permission")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"AUTHENTICATED", "PRINCIPAL", "KIND", "OPERATION", "PERMISSION"}, Rows: rows})
	case "queues":
		return runMessagingQueues(ctx, client, env, globals, args[1:])
	case "topics":
		return runMessagingTopics(ctx, client, env, globals, args[1:])
	case "subscriptions":
		return runMessagingSubscriptions(ctx, client, env, globals, args[1:])
	case "messages":
		return runMessagingMessages(ctx, client, env, globals, args[1:])
	default:
		return errors.New("sous-commande messaging inconnue")
	}
}

func messagingBase(namespace string) string {
	return "/api/v1/messaging/" + url.PathEscape(namespace)
}

func runMessagingQueues(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: messaging queues list|get|put|delete --namespace N [--name Q]")
	}
	var namespace, name, status, lockDuration string
	var maxSize int
	var duplicate, session, deadLetter, partitioning bool
	rest, err := parseFlags(env, "messaging queues "+args[0], args[1:], func(fs *flag.FlagSet) {
		fs.StringVar(&namespace, "namespace", "", "messaging namespace")
		fs.StringVar(&name, "name", "", "queue name")
		fs.StringVar(&status, "status", "Active", "queue status")
		fs.StringVar(&lockDuration, "lock-duration", "", "lock duration")
		fs.IntVar(&maxSize, "max-size-mb", 0, "max size in MB")
		fs.BoolVar(&duplicate, "requires-duplicate-detection", false, "requires duplicate detection")
		fs.BoolVar(&session, "requires-session", false, "requires session")
		fs.BoolVar(&deadLetter, "dead-lettering-on-message-expiration", false, "dead-lettering on expiration")
		fs.BoolVar(&partitioning, "enable-partitioning", false, "enable partitioning")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 && name == "" && args[0] != "list" {
		name = rest[0]
	}
	namespace = strings.TrimSpace(namespace)
	name = strings.TrimSpace(name)
	if namespace == "" {
		return errors.New("--namespace requis")
	}
	switch args[0] {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, messagingBase(namespace)+"/queues", nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asListItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "name"), strField(item, "status"), strField(item, "messageCount"), strField(item, "etag")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"QUEUE", "STATUS", "MESSAGES", "ETAG"}, Rows: rows})
	case "get":
		if name == "" {
			return errors.New("nom de file requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, messagingBase(namespace)+"/queues/"+url.PathEscape(name), nil, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "name"), strField(out, "status"), strField(out, "messageCount"), strField(out, "etag")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"QUEUE", "STATUS", "MESSAGES", "ETAG"}, Rows: rows})
	case "put", "create", "update":
		if name == "" {
			return errors.New("--name requis")
		}
		body := map[string]any{
			"status": status, "maxSizeInMegabytes": maxSize,
			"requiresDuplicateDetection": duplicate, "requiresSession": session,
			"deadLetteringOnMessageExpiration": deadLetter, "enablePartitioning": partitioning,
		}
		if lockDuration != "" {
			body["lockDuration"] = lockDuration
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPut, messagingBase(namespace)+"/queues/"+url.PathEscape(name), body, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "name"), strField(out, "status"), strField(out, "etag")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"QUEUE", "STATUS", "ETAG"}, Rows: rows})
	case "delete":
		if name == "" {
			return errors.New("nom de file requis")
		}
		if err := client.Do(ctx, http.MethodDelete, messagingBase(namespace)+"/queues/"+url.PathEscape(name), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": name}, nil)
	default:
		return errors.New("sous-commande queues inconnue")
	}
}

func runMessagingTopics(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: messaging topics list|get|put|delete --namespace N [--name T]")
	}
	var namespace, name, status string
	var maxSize, partitionCount int
	var partitioning bool
	rest, err := parseFlags(env, "messaging topics "+args[0], args[1:], func(fs *flag.FlagSet) {
		fs.StringVar(&namespace, "namespace", "", "messaging namespace")
		fs.StringVar(&name, "name", "", "topic name")
		fs.StringVar(&status, "status", "Active", "topic status")
		fs.IntVar(&maxSize, "max-size-mb", 0, "max size in MB")
		fs.IntVar(&partitionCount, "partition-count", 0, "partition count")
		fs.BoolVar(&partitioning, "enable-partitioning", false, "enable partitioning")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 && name == "" && args[0] != "list" {
		name = rest[0]
	}
	namespace = strings.TrimSpace(namespace)
	name = strings.TrimSpace(name)
	if namespace == "" {
		return errors.New("--namespace requis")
	}
	switch args[0] {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, messagingBase(namespace)+"/topics", nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asListItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "name"), strField(item, "status"), strField(item, "messageCount"), strField(item, "etag")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"TOPIC", "STATUS", "MESSAGES", "ETAG"}, Rows: rows})
	case "get":
		if name == "" {
			return errors.New("nom de topic requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, messagingBase(namespace)+"/topics/"+url.PathEscape(name), nil, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "name"), strField(out, "status"), strField(out, "messageCount"), strField(out, "etag")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"TOPIC", "STATUS", "MESSAGES", "ETAG"}, Rows: rows})
	case "put", "create", "update":
		if name == "" {
			return errors.New("--name requis")
		}
		body := map[string]any{"status": status, "maxSizeInMegabytes": maxSize, "enablePartitioning": partitioning, "partitionCount": partitionCount}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPut, messagingBase(namespace)+"/topics/"+url.PathEscape(name), body, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "name"), strField(out, "status"), strField(out, "etag")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"TOPIC", "STATUS", "ETAG"}, Rows: rows})
	case "delete":
		if name == "" {
			return errors.New("nom de topic requis")
		}
		if err := client.Do(ctx, http.MethodDelete, messagingBase(namespace)+"/topics/"+url.PathEscape(name), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": name}, nil)
	default:
		return errors.New("sous-commande topics inconnue")
	}
}

func runMessagingSubscriptions(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: messaging subscriptions list|get|put|delete --namespace N --topic T [--name S]")
	}
	var namespace, topic, name, status, lockDuration, ttl string
	var maxDelivery int
	var deadLetter bool
	rest, err := parseFlags(env, "messaging subscriptions "+args[0], args[1:], func(fs *flag.FlagSet) {
		fs.StringVar(&namespace, "namespace", "", "messaging namespace")
		fs.StringVar(&topic, "topic", "", "topic name")
		fs.StringVar(&name, "name", "", "subscription name")
		fs.StringVar(&status, "status", "Active", "subscription status")
		fs.StringVar(&lockDuration, "lock-duration", "", "lock duration")
		fs.StringVar(&ttl, "default-ttl", "", "default message TTL")
		fs.IntVar(&maxDelivery, "max-delivery-count", 0, "max delivery count")
		fs.BoolVar(&deadLetter, "dead-lettering-on-message-expiration", false, "dead-lettering on expiration")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 && name == "" && args[0] != "list" {
		name = rest[0]
	}
	namespace, topic, name = strings.TrimSpace(namespace), strings.TrimSpace(topic), strings.TrimSpace(name)
	if namespace == "" || topic == "" {
		return errors.New("--namespace et --topic requis")
	}
	base := messagingBase(namespace) + "/topics/" + url.PathEscape(topic) + "/subscriptions"
	switch args[0] {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base, nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asListItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "name"), strField(item, "status"), strField(item, "messageCount"), strField(item, "etag")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"SUBSCRIPTION", "STATUS", "MESSAGES", "ETAG"}, Rows: rows})
	case "get":
		if name == "" {
			return errors.New("nom de subscription requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base+"/"+url.PathEscape(name), nil, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "name"), strField(out, "status"), strField(out, "messageCount"), strField(out, "etag")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"SUBSCRIPTION", "STATUS", "MESSAGES", "ETAG"}, Rows: rows})
	case "put", "create", "update":
		if name == "" {
			return errors.New("--name requis")
		}
		body := map[string]any{"status": status, "lockDuration": lockDuration, "defaultMessageTimeToLive": ttl, "maxDeliveryCount": maxDelivery, "deadLetteringOnMessageExpiration": deadLetter}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPut, base+"/"+url.PathEscape(name), body, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "name"), strField(out, "status"), strField(out, "etag")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"SUBSCRIPTION", "STATUS", "ETAG"}, Rows: rows})
	case "delete":
		if name == "" {
			return errors.New("nom de subscription requis")
		}
		if err := client.Do(ctx, http.MethodDelete, base+"/"+url.PathEscape(name), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": name}, nil)
	default:
		return errors.New("sous-commande subscriptions inconnue")
	}
}

func runMessagingMessages(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: messaging messages send|receive|settle --namespace N (--queue Q | --topic T --subscription S)")
	}
	var namespace, queue, topic, subscription, body, messageID, contentType, lockToken, action, deadLetterReason string
	var maxMessages int
	var peek bool
	rest, err := parseFlags(env, "messaging messages "+args[0], args[1:], func(fs *flag.FlagSet) {
		fs.StringVar(&namespace, "namespace", "", "namespace")
		fs.StringVar(&queue, "queue", "", "queue name")
		fs.StringVar(&topic, "topic", "", "topic name")
		fs.StringVar(&subscription, "subscription", "", "subscription name")
		fs.StringVar(&body, "body", "", "message body")
		fs.StringVar(&messageID, "message-id", "", "message id")
		fs.StringVar(&contentType, "content-type", "", "content type")
		fs.IntVar(&maxMessages, "max-messages", 0, "max messages")
		fs.BoolVar(&peek, "peek", false, "peek messages")
		fs.StringVar(&lockToken, "lock-token", "", "lock token")
		fs.StringVar(&action, "action", "", "complete|abandon|deadletter")
		fs.StringVar(&deadLetterReason, "dead-letter-reason", "", "dead letter reason")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 && body == "" {
		body = rest[0]
	}
	namespace, queue, topic, subscription = strings.TrimSpace(namespace), strings.TrimSpace(queue), strings.TrimSpace(topic), strings.TrimSpace(subscription)
	if namespace == "" {
		return errors.New("--namespace requis")
	}
	base := messagingBase(namespace)
	path := ""
	switch {
	case queue != "":
		path = base + "/queues/" + url.PathEscape(queue) + "/messages"
	case topic != "" && subscription != "":
		path = base + "/topics/" + url.PathEscape(topic) + "/subscriptions/" + url.PathEscape(subscription) + "/messages"
	case topic != "":
		path = base + "/topics/" + url.PathEscape(topic) + "/messages"
	default:
		return errors.New("--queue ou --topic requis")
	}
	switch args[0] {
	case "send", "publish":
		if strings.TrimSpace(body) == "" {
			return errors.New("--body requis")
		}
		payload := map[string]any{"body": body}
		if messageID != "" {
			payload["messageId"] = messageID
		}
		if contentType != "" {
			payload["contentType"] = contentType
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, path, payload, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "messageId"), strField(out, "sequenceNumber"), strField(out, "lockToken")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"MESSAGE ID", "SEQUENCE", "LOCK TOKEN"}, Rows: rows})
	case "receive":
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
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, path, nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		if messages, ok := out["messages"].([]any); ok {
			for _, raw := range messages {
				msg := asObject(raw)
				rows = append(rows, []string{strField(msg, "messageId"), strField(msg, "body"), strField(msg, "sequenceNumber"), strField(msg, "lockToken")})
			}
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"MESSAGE ID", "BODY", "SEQUENCE", "LOCK TOKEN"}, Rows: rows})
	case "settle":
		if lockToken == "" || action == "" {
			return errors.New("--lock-token et --action requis")
		}
		payload := map[string]any{}
		if deadLetterReason != "" {
			payload["deadLetterReason"] = deadLetterReason
		}
		target := "/" + url.PathEscape(lockToken) + "/" + url.PathEscape(action)
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, path+target, payload, &out); err != nil {
			return err
		}
		rows := [][]string{{fmt.Sprintf("%v", out["settled"]), strField(out, "action")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"SETTLED", "ACTION"}, Rows: rows})
	default:
		return errors.New("sous-commande messages inconnue")
	}
}

func runDNS(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: dns zones|records ...")
	}
	switch args[0] {
	case "zones":
		return runDNSZones(ctx, client, env, globals, args[1:])
	case "records":
		return runDNSRecords(ctx, client, env, globals, args[1:])
	default:
		return errors.New("sous-commande dns inconnue")
	}
}

func dnsBase(subscription, group, apiVersion string) string {
	if strings.TrimSpace(apiVersion) == "" {
		apiVersion = "2023-07-01"
	}
	return "/api/v1/dns/zones/subscriptions/" + url.PathEscape(subscription) + "/resourceGroups/" + url.PathEscape(group) + "/providers/Microsoft.Network/dnsZones?api-version=" + url.QueryEscape(apiVersion)
}

func runDNSZones(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: dns zones list|get|put|delete --subscription-id S --group G [--zone Z]")
	}
	var subscription, group, zone, location, apiVersion, tags string
	rest, err := parseFlags(env, "dns zones "+args[0], args[1:], func(fs *flag.FlagSet) {
		fs.StringVar(&subscription, "subscription-id", "", "subscription id")
		fs.StringVar(&group, "group", "", "resource group")
		fs.StringVar(&zone, "zone", "", "zone name")
		fs.StringVar(&location, "location", "global", "location")
		fs.StringVar(&apiVersion, "api-version", "2023-07-01", "DNS api-version")
		fs.StringVar(&tags, "tags", "", "comma-separated key=value tags")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 && zone == "" {
		zone = rest[0]
	}
	subscription, group, zone = strings.TrimSpace(subscription), strings.TrimSpace(group), strings.TrimSpace(zone)
	if subscription == "" || group == "" {
		return errors.New("--subscription-id et --group requis")
	}
	base := dnsBase(subscription, group, apiVersion)
	basePath, query, _ := strings.Cut(base, "?")
	switch args[0] {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base, nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		if items, ok := out["value"].([]any); ok {
			for _, raw := range items {
				item := asObject(raw)
				rows = append(rows, []string{strField(item, "name"), strField(item, "location"), strField(item, "etag")})
			}
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"ZONE", "LOCATION", "ETAG"}, Rows: rows})
	case "get":
		if zone == "" {
			return errors.New("--zone requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, basePath+"/"+url.PathEscape(zone)+"?"+query, nil, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "name"), strField(out, "location"), strField(out, "etag")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"ZONE", "LOCATION", "ETAG"}, Rows: rows})
	case "put", "create", "update":
		if zone == "" {
			return errors.New("--zone requis")
		}
		payload := map[string]any{"location": location}
		if strings.TrimSpace(tags) != "" {
			tagMap := map[string]string{}
			for _, pair := range strings.Split(tags, ",") {
				k, v, ok := strings.Cut(strings.TrimSpace(pair), "=")
				if !ok || strings.TrimSpace(k) == "" {
					return errors.New("--tags doit être une liste key=value")
				}
				tagMap[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
			payload["tags"] = tagMap
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPut, basePath+"/"+url.PathEscape(zone)+"?"+query, payload, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "name"), strField(out, "location"), strField(out, "etag")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"ZONE", "LOCATION", "ETAG"}, Rows: rows})
	case "delete":
		if zone == "" {
			return errors.New("--zone requis")
		}
		if err := client.Do(ctx, http.MethodDelete, basePath+"/"+url.PathEscape(zone)+"?"+query, nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": zone}, nil)
	default:
		return errors.New("sous-commande zones inconnue")
	}
}

func runDNSRecords(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: dns records list|get|put|delete --subscription-id S --group G --zone Z --type T --name N")
	}
	var subscription, group, zone, recordType, name, apiVersion, cname, txt, a, aaaa, propsJSON, metadata string
	var ttl int
	rest, err := parseFlags(env, "dns records "+args[0], args[1:], func(fs *flag.FlagSet) {
		fs.StringVar(&subscription, "subscription-id", "", "subscription id")
		fs.StringVar(&group, "group", "", "resource group")
		fs.StringVar(&zone, "zone", "", "zone name")
		fs.StringVar(&recordType, "type", "", "record type (A, AAAA, CNAME, TXT, MX, NS, PTR, SRV, CAA, SOA)")
		fs.StringVar(&name, "name", "", "record name (@ for apex)")
		fs.IntVar(&ttl, "ttl", 300, "record TTL")
		fs.StringVar(&a, "a", "", "comma-separated IPv4 addresses")
		fs.StringVar(&aaaa, "aaaa", "", "comma-separated IPv6 addresses")
		fs.StringVar(&cname, "cname", "", "CNAME target")
		fs.StringVar(&txt, "txt", "", "comma-separated TXT values")
		fs.StringVar(&propsJSON, "properties-json", "", "raw DNS properties JSON")
		fs.StringVar(&metadata, "metadata", "", "comma-separated key=value metadata")
		fs.StringVar(&apiVersion, "api-version", "2023-07-01", "DNS api-version")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 && name == "" {
		name = rest[0]
	}
	subscription, group, zone, name, recordType = strings.TrimSpace(subscription), strings.TrimSpace(group), strings.TrimSpace(zone), strings.TrimSpace(name), strings.ToUpper(strings.TrimSpace(recordType))
	if subscription == "" || group == "" || zone == "" {
		return errors.New("--subscription-id, --group et --zone requis")
	}
	basePath, query, _ := strings.Cut(dnsBase(subscription, group, apiVersion), "?")
	zonePath := basePath + "/" + url.PathEscape(zone)
	switch args[0] {
	case "list":
		path := zonePath + "/recordsets?" + query
		if recordType != "" {
			path = zonePath + "/" + url.PathEscape(recordType) + "?" + query
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, path, nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		if items, ok := out["value"].([]any); ok {
			for _, raw := range items {
				item := asObject(raw)
				rows = append(rows, []string{strField(item, "name"), strField(item, "type"), strField(item, "etag")})
			}
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"NAME", "TYPE", "ETAG"}, Rows: rows})
	case "get":
		if recordType == "" || name == "" {
			return errors.New("--type et --name requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, zonePath+"/"+url.PathEscape(recordType)+"/"+url.PathEscape(name)+"?"+query, nil, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "name"), strField(out, "type"), strField(out, "etag")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"NAME", "TYPE", "ETAG"}, Rows: rows})
	case "put", "create", "update":
		if recordType == "" || name == "" {
			return errors.New("--type et --name requis")
		}
		properties := map[string]any{"TTL": ttl}
		if strings.TrimSpace(propsJSON) != "" {
			if err := json.Unmarshal([]byte(propsJSON), &properties); err != nil {
				return errors.New("--properties-json invalide")
			}
		}
		if strings.TrimSpace(metadata) != "" {
			meta := map[string]string{}
			for _, pair := range strings.Split(metadata, ",") {
				k, v, ok := strings.Cut(strings.TrimSpace(pair), "=")
				if !ok || strings.TrimSpace(k) == "" {
					return errors.New("--metadata doit être une liste key=value")
				}
				meta[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
			properties["metadata"] = meta
		}
		if strings.TrimSpace(a) != "" {
			records := []map[string]string{}
			for _, v := range strings.Split(a, ",") {
				if v = strings.TrimSpace(v); v != "" {
					records = append(records, map[string]string{"ipv4Address": v})
				}
			}
			properties["ARecords"] = records
		}
		if strings.TrimSpace(aaaa) != "" {
			records := []map[string]string{}
			for _, v := range strings.Split(aaaa, ",") {
				if v = strings.TrimSpace(v); v != "" {
					records = append(records, map[string]string{"ipv6Address": v})
				}
			}
			properties["AAAARecords"] = records
		}
		if strings.TrimSpace(cname) != "" {
			properties["CNAMERecord"] = map[string]string{"cname": strings.TrimSpace(cname)}
		}
		if strings.TrimSpace(txt) != "" {
			values := []string{}
			for _, v := range strings.Split(txt, ",") {
				if v = strings.TrimSpace(v); v != "" {
					values = append(values, v)
				}
			}
			properties["TXTRecords"] = []map[string]any{{"value": values}}
		}
		payload := map[string]any{"properties": properties}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPut, zonePath+"/"+url.PathEscape(recordType)+"/"+url.PathEscape(name)+"?"+query, payload, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "name"), strField(out, "type"), strField(out, "etag")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"NAME", "TYPE", "ETAG"}, Rows: rows})
	case "delete":
		if recordType == "" || name == "" {
			return errors.New("--type et --name requis")
		}
		if err := client.Do(ctx, http.MethodDelete, zonePath+"/"+url.PathEscape(recordType)+"/"+url.PathEscape(name)+"?"+query, nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": name}, nil)
	default:
		return errors.New("sous-commande records inconnue")
	}
}

// runPlatformServiceStatus shows the effective platform service status,
// configuration and delivery agents without exposing secrets.
func runPlatformServiceStatus(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: platform service status <service>")
	}
	serviceID := strings.TrimSpace(args[0])
	if serviceID == "" {
		return errors.New("service requis")
	}
	path := "/api/v1/platform/services/" + esc(serviceID)
	if serviceID == "pipelines" || serviceID == "registry" {
		path += "/status"
	}
	var out map[string]any
	if err := client.Do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return err
	}
	rows := [][]string{{
		serviceID, strField(out, "configured"), strField(out, "available"),
		strField(out, "running"), strField(out, "enabled"), strField(out, "endpoint"),
	}}
	return writeCommandOutput(env, globals, out, &Table{
		Columns: []string{"SERVICE", "CONFIGURED", "AVAILABLE", "RUNNING", "ENABLED", "ENDPOINT"},
		Rows:    rows,
	})
}
