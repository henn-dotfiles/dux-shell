package displaymode

import (
	"errors"
	"fmt"

	"github.com/duxlabs-dev/dux-go/ipc"
	"github.com/duxlabs-dev/dux-shell/core/internal/server/models"
)

func HandleRequest(conn *ipc.ConnWriter, req ipc.Request, m *Manager) {
	if m == nil {
		conn.RespondError(req.ID, "displaymode manager not initialized")
		return
	}
	value, _ := req.Get[string]("value")
	var err error
	switch req.Method {
	case "displaymode.getState":
		conn.Respond(req.ID, m.GetState())
		return
	case "displaymode.set":
		err = m.Set(value)
	case "displaymode.toggle":
		err = m.Toggle()
	case "displaymode.setMode":
		err = m.SetMode(value)
	case "displaymode.setPlacement":
		err = m.SetPlacement(value)
	case "displaymode.setOutput":
		output, _ := req.Get[string]("output")
		err = m.SetOutput(output, value)
	case "displaymode.setPosition":
		output, _ := req.Get[string]("output")
		x, okX := req.Get[float64]("x")
		y, okY := req.Get[float64]("y")
		if !okX || !okY {
			err = errors.New("missing x or y")
			break
		}
		err = m.SetPosition(output, int32(x), int32(y))
	case "displaymode.arm":
		err = m.Arm()
	case "displaymode.confirm":
		err = m.Confirm()
	case "displaymode.revert":
		err = m.Revert()
	default:
		err = fmt.Errorf("unknown method: %s", req.Method)
	}
	if err != nil {
		conn.RespondError(req.ID, err.Error())
		return
	}
	conn.Respond(req.ID, models.SuccessResult{Success: true})
}
