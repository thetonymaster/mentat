package main

import (
	"fmt"
	"slices"
	"time"
)

// Deliberate defects, switched on with the BUG environment variable. They exist to
// prove the feature file goes red when the app misbehaves; see verify.sh.
const (
	bugNone           = ""
	bugAcceptInvalid  = "accept_invalid"   // the API publishes orders it should refuse
	bugOversell       = "oversell"         // inventory reserves stock it does not have
	bugNoCompensation = "no_compensation"  // inventory keeps stock after a failed payment
	bugNoDedupe       = "no_dedupe"        // payment charges again on redelivery
	bugNoRetry        = "no_retry"         // payment gives up on the first timeout
	bugDropPoison     = "drop_poison"      // payment silently discards what it cannot process
	bugShipUnpaid     = "ship_unpaid"      // shipping reacts to the reservation, not the payment
	bugSlowNotify     = "slow_notify"      // notification stalls and breaks the latency budget
	bugLateShipUnpaid = "late_ship_unpaid" // ship_unpaid, but after Mentat's settle window
)

var allBugs = []string{bugNone, bugAcceptInvalid, bugOversell, bugNoCompensation, bugNoDedupe,
	bugNoRetry, bugDropPoison, bugShipUnpaid, bugSlowNotify, bugLateShipUnpaid}

const (
	slowNotifyDelay = 3 * time.Second
	lateShipDelay   = 12 * time.Second
)

// parseBug rejects unknown names: a typo would otherwise run the healthy app and
// report that the specs missed a defect.
func parseBug(name string) (string, error) {
	if !slices.Contains(allBugs, name) {
		return "", fmt.Errorf("BUG: unknown defect %q (want one of %q)", name, allBugs[1:])
	}
	return name, nil
}

// subscriptionsFor returns the events a service binds to, including the wrong ones
// a defect makes it bind to.
func subscriptionsFor(service, bug string) []string {
	if service == svcShipping && (bug == bugShipUnpaid || bug == bugLateShipUnpaid) {
		return []string{evInventoryReserved}
	}
	return subscriptions[service]
}
