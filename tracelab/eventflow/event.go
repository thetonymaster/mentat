package main

import "context"

// Service names. Each runs as its own process with its own service.name.
const (
	svcAPI          = "api"
	svcInventory    = "inventory"
	svcPayment      = "payment"
	svcShipping     = "shipping"
	svcNotification = "notification"
)

// Event types, used both as routing keys on the topic exchange and as the AMQP
// message type. The type survives the retry queue; the routing key does not.
const (
	evOrderPlaced       = "order.placed"
	evInventoryReserved = "inventory.reserved"
	evInventoryRejected = "inventory.rejected"
	evPaymentCaptured   = "payment.captured"
	evPaymentDeclined   = "payment.declined"
	evPaymentFailed     = "payment.failed"
	evOrderShipped      = "order.shipped"
)

var allEvents = []string{evOrderPlaced, evInventoryReserved, evInventoryRejected,
	evPaymentCaptured, evPaymentDeclined, evPaymentFailed, evOrderShipped}

// subscriptions is the choreography: which events each service reacts to.
var subscriptions = map[string][]string{
	svcAPI: {evInventoryReserved, evInventoryRejected, evPaymentCaptured,
		evPaymentDeclined, evPaymentFailed, evOrderShipped},
	svcInventory:    {evOrderPlaced, evPaymentDeclined, evPaymentFailed},
	svcPayment:      {evInventoryReserved},
	svcShipping:     {evPaymentCaptured},
	svcNotification: {evInventoryRejected, evPaymentDeclined, evPaymentFailed, evOrderShipped},
}

// Order is the payload every event carries.
type Order struct {
	ID       string `json:"orderId"`
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
	Card     string `json:"card"`
}

// Message is one delivery as a handler sees it.
type Message struct {
	Type        string
	Order       Order
	Attempt     int  // 1-based; grows each time the message passes the retry queue
	Redelivered bool // set by the broker after a requeue
}

// Disposition tells the bus how to settle a delivery.
type Disposition int

const (
	Ack        Disposition = iota // done
	Requeue                       // hand back to the broker for immediate redelivery
	Retry                         // park in the delay queue, then deliver again with Attempt+1
	DeadLetter                    // give up; the broker moves it to the dead-letter queue
)

// Handler reacts to one message. An error means the handler could not do its job;
// the bus marks the span failed and dead-letters the message.
type Handler func(ctx context.Context, m Message) (Disposition, error)

// Publisher emits a domain event.
type Publisher interface {
	Publish(ctx context.Context, eventType string, o Order) error
}
