// Package services is Intake's application layer: it owns the business rules
// for samples and test results, so that they apply however a request arrives.
//
// Inbound adapters (routers for HTTP, consumers for queued messages) translate
// requests into service calls and translate the answers back. Services in turn
// reach storage, messaging, and other QMEssentials services through the
// interfaces of the repositories, messaging, and clients packages.
package services
