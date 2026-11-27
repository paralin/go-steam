// Package keyvalues decodes Valve's text KeyValues format, which Steam uses
// for product info, app manifests and library metadata.
package keyvalues

import "strings"

// KeyValue is one node of a KeyValues tree. A node holds either a string
// value or children, never both.
type KeyValue struct {
	// Key is the node's name as written.
	Key string
	// Value is the node's string value; empty for a node with children.
	Value string
	// Children are the node's nested nodes in written order. Keys may repeat.
	Children []*KeyValue
}

// Child returns the first child whose key matches key without case
// distinction, or nil. A nil receiver returns nil, so lookups chain.
func (kv *KeyValue) Child(key string) *KeyValue {
	if kv == nil {
		return nil
	}
	for _, child := range kv.Children {
		if strings.EqualFold(child.Key, key) {
			return child
		}
	}
	return nil
}

// Lookup follows keys from kv through Child and returns the node at the end
// of the path, or nil when any step is missing.
func (kv *KeyValue) Lookup(keys ...string) *KeyValue {
	for _, key := range keys {
		kv = kv.Child(key)
	}
	return kv
}

// String returns the node's value, or an empty string for a nil node.
func (kv *KeyValue) String() string {
	if kv == nil {
		return ""
	}
	return kv.Value
}
