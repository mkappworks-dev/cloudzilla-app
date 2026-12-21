package fragments

import (
	"strings"

	"github.com/a-h/templ"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// topicNames returns the topic names as a comma-separated string.
func topicNames(topics []model.Topic) string {
	names := make([]string, len(topics))
	for i, t := range topics {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}

func fieldHintAttrs(attrs templ.Attributes, id, hint string) templ.Attributes {
	if hint != "" {
		attrs["aria-describedby"] = id + "-hint"
	}
	return attrs
}
