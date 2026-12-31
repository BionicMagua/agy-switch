package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"agyswitch/internal/apperr"
	"agyswitch/internal/applog"
	"agyswitch/internal/core"
	"agyswitch/internal/procs"
)

// Bridge exposes the commands used by the frontend.
type Bridge struct{}

// Invoke dispatches a frontend command and returns its result or error.
func (b Bridge) Invoke(ctx context.Context, cmd string, args json.RawMessage) (any, error) {
	result, err := b.invoke(ctx, cmd, args)
	if err != nil {
		return nil, apperr.LogAndTranslate(applog.Error, cmd, err)
	}
	return result, nil
}

func (Bridge) invoke(_ context.Context, cmd string, args json.RawMessage) (any, error) {
	switch cmd {
	case "get_state":
		return core.GetState()
	case "save_profile":
		var in struct {
			Name       *string `json:"name"`
			IncludeADC *bool   `json:"includeAdc"`
		}
		if err := decodeArgs(cmd, args, &in); err != nil {
			return nil, err
		}
		if in.Name == nil || in.IncludeADC == nil {
			return nil, fmt.Errorf("%s 参数无效: 需要 name 和 includeAdc", cmd)
		}
		return nil, core.SaveProfile(*in.Name, *in.IncludeADC)
	case "delete_profile":
		var in struct {
			Name *string `json:"name"`
		}
		if err := decodeArgs(cmd, args, &in); err != nil {
			return nil, err
		}
		if in.Name == nil {
			return nil, fmt.Errorf("%s 参数无效: 需要 name", cmd)
		}
		return nil, core.DeleteProfile(*in.Name)
	case "switch_profile":
		var in struct {
			Name      *string `json:"name"`
			CliPolicy *string `json:"cliPolicy"`
			Force     *bool   `json:"force"`
		}
		if err := decodeArgs(cmd, args, &in); err != nil {
			return nil, err
		}
		if in.Name == nil || in.CliPolicy == nil || in.Force == nil {
			return nil, fmt.Errorf("%s 参数无效: 需要 name、cliPolicy 和 force", cmd)
		}
		policy, err := procs.ParseCliPolicy(*in.CliPolicy)
		if err != nil {
			return nil, err
		}
		return core.SwitchProfile(*in.Name, policy, *in.Force)
	case "login_new":
		var in struct {
			CliPolicy *string `json:"cliPolicy"`
		}
		if err := decodeArgs(cmd, args, &in); err != nil {
			return nil, err
		}
		if in.CliPolicy == nil {
			return nil, fmt.Errorf("%s 参数无效: 需要 cliPolicy", cmd)
		}
		policy, err := procs.ParseCliPolicy(*in.CliPolicy)
		if err != nil {
			return nil, err
		}
		return core.LoginNew(policy)
	case "launch":
		return nil, core.Launch()
	case "get_launch_settings":
		return core.GetLaunchSettings()
	case "set_debug_mode":
		var in struct {
			Enabled *bool `json:"enabled"`
		}
		if err := decodeArgs(cmd, args, &in); err != nil {
			return nil, err
		}
		if in.Enabled == nil {
			return nil, fmt.Errorf("%s 参数无效: 需要 enabled", cmd)
		}
		return core.SetDebugMode(*in.Enabled)
	case "restart_app":
		return nil, core.RestartApp()
	default:
		return nil, fmt.Errorf("未知命令: %s", cmd)
	}
}

func decodeArgs(cmd string, args json.RawMessage, dst any) error {
	args = bytes.TrimSpace(args)
	if len(args) == 0 || bytes.Equal(args, []byte("null")) {
		return fmt.Errorf("%s 参数无效: 需要 JSON 对象", cmd)
	}
	if err := json.Unmarshal(args, dst); err != nil {
		return apperr.InvalidArgs(cmd, err)
	}
	return nil
}
