package main

import (
	"fmt"
	"slices"

	amqp "github.com/rabbitmq/amqp091-go"
)

// firehoseEvent is one `publish.<exchange>` message from RabbitMQ's firehose
// tracer, reduced to what a ROUTE span needs.
type firehoseEvent struct {
	Exchange     string
	RoutingKey   string
	RoutedQueues []string
	MessageID    string
	// Carrier holds the string headers of the traced message: traceparent and
	// baggage travel there.
	Carrier map[string]string
}

// parseFirehose reads the headers RabbitMQ puts on a firehose publish event. A
// missing routed_queues header means the broker cannot tell us where the message
// went; that is an error, not an empty route, or the ledger would close on nothing.
func parseFirehose(h amqp.Table) (firehoseEvent, error) {
	var ev firehoseEvent
	exch, ok := h["exchange_name"].(string)
	if !ok {
		return ev, fmt.Errorf("firehose header exchange_name: expected string, got %T", h["exchange_name"])
	}
	ev.Exchange = exch
	keys, err := stringArray(h, "routing_keys")
	if err != nil {
		return ev, err
	}
	if len(keys) == 0 {
		return ev, fmt.Errorf("firehose header routing_keys: expected at least one key, got none")
	}
	ev.RoutingKey = keys[0]
	if ev.RoutedQueues, err = stringArray(h, "routed_queues"); err != nil {
		return ev, err
	}
	props, ok := h["properties"].(amqp.Table)
	if !ok {
		return ev, fmt.Errorf("firehose header properties: expected table, got %T", h["properties"])
	}
	if id, present := props["message_id"]; present {
		if ev.MessageID, ok = id.(string); !ok {
			return ev, fmt.Errorf("firehose property message_id: expected string, got %T", id)
		}
	}
	ev.Carrier = map[string]string{}
	if raw, present := props["headers"]; present {
		hdrs, ok := raw.(amqp.Table)
		if !ok {
			return ev, fmt.Errorf("firehose property headers: expected table, got %T", raw)
		}
		for k, v := range hdrs {
			switch v := v.(type) {
			case string:
				ev.Carrier[k] = v
			case []byte:
				ev.Carrier[k] = string(v)
			}
			// Other types (x-attempt is an int) carry no trace context.
		}
	}
	return ev, nil
}

func stringArray(h amqp.Table, key string) ([]string, error) {
	raw, ok := h[key].([]any)
	if !ok {
		return nil, fmt.Errorf("firehose header %s: expected array, got %T", key, h[key])
	}
	out := make([]string, 0, len(raw))
	for i, v := range raw {
		switch v := v.(type) {
		case string:
			out = append(out, v)
		case []byte:
			out = append(out, string(v))
		default:
			return nil, fmt.Errorf("firehose header %s[%d]: expected string, got %T", key, i, v)
		}
	}
	return out, nil
}

// mgmtQueue is one entry of the management API's GET /api/queues/{vhost}.
type mgmtQueue struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

// delayTarget returns the queue a delay queue hands its messages to, or "" when q
// is not a delay queue. A delay queue holds messages for a TTL and then dead-letters
// them through the default exchange, which routes by queue name to the routing key.
func delayTarget(args map[string]any) string {
	if _, ttl := args["x-message-ttl"]; !ttl {
		return ""
	}
	exch, ok := args["x-dead-letter-exchange"].(string)
	if !ok || exch != "" {
		return ""
	}
	key, _ := args["x-dead-letter-routing-key"].(string)
	return key
}

// delayTargets maps each delay queue to the queue it feeds.
func delayTargets(queues []mgmtQueue) map[string]string {
	out := map[string]string{}
	for _, q := range queues {
		if t := delayTarget(q.Arguments); t != "" {
			out[q.Name] = t
		}
	}
	return out
}

// maxDelayHops bounds the walk through delay queues; a cycle would otherwise never end.
const maxDelayHops = 8

// obligations turns the queues the broker routed a message to into the queues some
// consumer owes work from. A delay queue is replaced by the queue it feeds; a queue
// in ignore is dropped; every other queue stays, whether or not anything reads it
// right now. A consumer that is down therefore leaves its item open, and the run
// fails loudly, instead of the obligation quietly disappearing.
func obligations(routed []string, delays map[string]string, ignore map[string]bool) ([]string, error) {
	out := []string{}
	for _, q := range routed {
		cur := q
		for hop := 0; ; hop++ {
			next, isDelay := delays[cur]
			if !isDelay {
				break
			}
			if hop == maxDelayHops {
				return nil, fmt.Errorf("queue %q: more than %d delay-queue hops, starting from %q", cur, maxDelayHops, q)
			}
			cur = next
		}
		if !ignore[cur] && !slices.Contains(out, cur) {
			out = append(out, cur)
		}
	}
	return out, nil
}
