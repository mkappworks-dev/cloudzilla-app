package handler

import "github.com/mkappworks-dev/cloudzilla-app/internal/service"

const (
	stackedBaseMessage   = service.StackedBaseMessage
	stackedUpdateMessage = "this pull request is stacked on another one: restack it instead"
	// needsRestackUpdateMessage holds outside a Stack too: a merge commit in the branch would stop its restack.
	needsRestackUpdateMessage = "this pull request needs a restack, which a merge commit in its branch would block"
)
