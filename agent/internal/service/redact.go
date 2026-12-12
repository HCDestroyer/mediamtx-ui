package service

import "nodo/agent/internal/media"

// redactURL hides credentials and secret options of an address before it is shown or logged.
func redactURL(url string) string { return media.Redact(url) }
