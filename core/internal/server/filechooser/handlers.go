package filechooser

import (
	"github.com/duxlabs-dev/dux-go/ipc"
)

func HandleRequest(conn *ipc.ConnWriter, req ipc.Request, manager *Manager) {
	switch req.Method {
	case "filechooser.respond":
		handleRespond(conn, req, manager)
	default:
		conn.RespondError(req.ID, "unknown method")
	}
}

// handleRespond takes {id, accepted, paths}: the shell's answer to a request.
func handleRespond(conn *ipc.ConnWriter, req ipc.Request, manager *Manager) {
	id, ok := req.Get[string]("id")
	if !ok {
		conn.RespondError(req.ID, "invalid id parameter")
		return
	}
	var paths []string
	if raw, ok := req.Get[[]any]("paths"); ok {
		for _, p := range raw {
			if s, ok := p.(string); ok && s != "" {
				paths = append(paths, s)
			}
		}
	}
	if !manager.Respond(id, paths, req.GetOr("accepted", false)) {
		conn.RespondError(req.ID, "unknown or closed request")
		return
	}
	conn.Respond(req.ID, "ok")
}
