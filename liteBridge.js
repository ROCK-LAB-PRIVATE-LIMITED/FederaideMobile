import { uiText } from './uiText';

export const PROTOCOL_VERSION = 1;
export const KEYSTORE_PASSWORD_KEY = 'fedlite_mobile_keystore_password';
export const SECURE_STORE_OPTIONS = { requireAuthentication: true };

export function bridgeError(code, detail) {
  switch (code) {
    case 'authentication_failed':
    case 'authentication_required':
      return uiText('mobile_lite_unlock_failed');
    case 'keyring_exists':
      return uiText('mobile_lite_keyring_exists');
    case 'cannot_delete_last_agent':
      return uiText('cannot_delete_last_agent');
    case 'active_team':
      return uiText('mobile_lite_unregister_active_team');
    case 'oauth_in_progress':
      return uiText('mobile_lite_oauth_in_progress');
    case 'engine_in_use':
      return uiText('mobile_lite_engine_in_use');
    case 'unknown_agent':
      return uiText('mobile_lite_unknown_agent');
    case 'engine_busy':
      return uiText('mobile_lite_engine_in_use');
    case 'unknown_mcp_tool':
      return uiText('mobile_lite_mcp_tool_missing');
    case 'invalid_ui_language':
      return uiText('mobile_lite_language_invalid');
    case 'terminal_session_closed':
      return uiText('mobile_lite_terminal_exited');
    case 'terminal_open_failed':
      return detail || uiText('mobile_lite_terminal_unavailable');
    case 'terminal_input_busy':
      return uiText('mobile_lite_terminal_input_busy');
    case 'terminal_input_too_large':
      return uiText('mobile_lite_terminal_input_large');
    case 'unknown_action':
      return uiText('mobile_lite_action_unavailable');
    default:
      return detail || uiText('mobile_lite_action_failed');
  }
}

export function requestForWebView(message) {
  const { action } = message;
  switch (action) {
    case 'get_agent_data':
      return { action: 'get_agent', name: message.name };
    case 'patch_agent_settings':
    case 'save_agent_data':
      return { action, agent: message.fields, is_new: message.is_new, old_name: message.old_name };
    case 'tool_response':
      return {
        action, call_id: message.call_id, approved: message.approved === true,
        text: typeof message.response === 'string' ? message.response : '',
        operation: message.operation,
      };
    case 'keyring_unlock':
    case 'keyring_initialize':
    case 'keyring_reset':
    case 'cycle_mode':
      return null;
    default: {
      const { password, id, ...request } = message;
      return typeof action === 'string' ? request : null;
    }
  }
}

export function webEvents(message) {
  if (message.type === 'response') {
    const { action, ok } = message;
    const error = ok ? '' : bridgeError(message.code, message.detail);
    switch (action) {
      case 'save_agent_data':
        return [
          { type: 'agent_save_status', status: ok ? 'success' : 'failed', error },
          ...(ok ? statusEvents(message.status, true) : []),
        ];
      case 'patch_agent_settings':
        return ok ? [
          { type: 'log', content: uiText('mobile_lite_agent_settings_saved') },
          ...statusEvents(message.status, true),
        ] : [{ type: 'log', content: error }];
      case 'get_agent':
        return ok ? [{ type: 'agent_data', data: message.agent, all_tools: message.tools, tool_permissions: message.tool_permissions }] : [{ type: 'log', content: error }];
      case 'save_mcp_config':
        return [{ type: 'mcp_save_status', status: ok ? 'success' : 'error', error }];
      case 'query_mcp_tools':
        return [{
          type: 'mcp_query_status', status: ok ? 'done' : 'error', error,
          tools: message.tools?.map(name => ({ name, description: '' })),
        }];
      case 'get_mcp_commands':
        return ok ? [{ type: 'mcp_commands', tools: message.tools, servers: message.servers }] : [];
      case 'mcp_command':
        return [{ type: 'notice', content: ok ? uiText('mobile_lite_mcp_updated') : error }];
      case 'get_mcp_config':
        return ok ? [{ type: 'mcp_config_data', config: message.config }] : [{ type: 'log', content: error }];
      case 'get_inner_life':
        return ok ? [{ type: 'inner_life_data', data: message.data }] : [{ type: 'inner_life_error', error }];
      case 'save_global_settings':
        return [{ type: 'global_settings_saved', ok, data: message.data, error }];
      case 'get_worker_report':
        return ok ? [{ type: 'worker_report_data', value: message.value, content: message.content }] : [];
      case 'get_memory':
      case 'get_skills':
      case 'list_mcp_tools':
      case 'reload_mcp': {
        if (!ok) return [{ type: 'notice', content: error }];
        const title = action === 'get_memory' ? 'mobile_lite_memory' :
          action === 'get_skills' ? 'mobile_lite_skills' : 'mobile_lite_mcp';
        return [{ type: 'command_output', title: uiText(title), content: message.content }];
      }
      case 'set_ui_language':
        return ok ? [{ type: 'global_settings_data', data: message.data }] : [{ type: 'notice', content: error }];
      case 'terminal_open':
      case 'terminal_write':
      case 'terminal_resize':
      case 'terminal_close':
        return [{ type: 'terminal_action_result', action, ok, session_id: message.session_id, error }];
      case 'get_global_settings':
        return ok ? [{ type: 'global_settings_data', data: message.data }] : [{ type: 'log', content: error }];
      case 'list_workspace':
        return ok ? [{ ...message, type: 'workspace_list' }] : [{ type: 'log', content: error }];
      case 'prepare_share':
        return ok ? [] : [{ type: 'log', content: error }];
      case 'delete_workspace_item':
        return ok ? [{ type: 'workspace_changed' }] : [{ type: 'log', content: error }];
      case 'clear_workspace_cache':
        return ok ? [{ type: 'workspace_cache_cleared', count: message.count }] : [{ type: 'log', content: error }];
      case 'get_sessions':
        return ok ? [{ type: 'sessions_list_data', sessions: message.sessions }] : [{ type: 'log', content: error }];
      case 'get_teams':
      case 'save_team':
      case 'delete_team':
        return ok ? [{ type: 'teams_data', teams: message.teams, editing_team: message.editing_team }] : [{ type: 'log', content: error }];
      case 'get_suggestions':
        return [{ type: 'suggestions', matches: message.matches || [], prefix: message.prefix, value: message.value }];
      case 'get_current_chat':
      case 'load_session':
        return ok ? [
          { type: 'clear_chat', is_nomem: message.status.is_nomem },
          ...(message.messages || []).map(entry => ({ type: 'message_block', ...entry, is_markdown: true, silent: true })),
          ...statusEvents(message.status, true),
        ] : [{ type: 'log', content: error }];
      default:
        if (!ok) return [{ type: 'notice', content: error }];
        return [
          ...((action === 'clear_all' || message.cleared) ? [{ type: 'clear_chat', is_nomem: message.status.is_nomem }] : []),
          ...statusEvents(message.status, ['get_status', 'keyring_unlock', 'keyring_initialize', 'select_agent', 'delete_agent', 'switch_team'].includes(action)),
        ];
    }
  }
  switch (message.type) {
    case 'turn_start':
    case 'turn_end':
      return [{ ...message, type: 'spinner', show: message.type === 'turn_start' }];
    case 'ai_start':
      return [{ type: 'mount_ai_box', agent_name: message.agent, color: message.color }];
    case 'ai_delta':
      return [{ type: 'update_ai_box', agent: message.agent, content: message.content }];
    case 'oauth_prompt':
      if (message.in_chat) return [{ type: 'oauth_code', url: message.url,
        message: uiText('mobile_lite_oauth_code', { code: message.user_code }) }];
      return [{ type: 'chatgpt_oauth_status', status: 'pending', url: message.url, user_code: message.user_code,
        message: uiText('mobile_lite_oauth_code', { code: message.user_code }) }];
    case 'oauth_result':
      if (message.in_chat) return [{ type: 'log', content: message.ok
        ? uiText('mobile_authenticated_with_chatgpt') : bridgeError('', message.detail) }];
      return [{ type: 'chatgpt_oauth_status', status: message.ok ? 'success' : 'failed',
        message: message.ok ? uiText('mobile_authenticated_with_chatgpt') : bridgeError('', message.detail) }];
    case 'clarification':
      return [{ ...message, type: 'confirm_tool', tool_name: 'get_user_clarification', agent_name: message.agent, arguments: { options: message.options } }];
    case 'confirm_tool':
      return [{ ...message, type: 'confirm_tool', agent_name: message.agent }];
    case 'confirm_team_dispatch':
      return [{ ...message, type: 'confirm_tool', agent_name: message.sender, tool_name: 'team_dispatch', arguments: { instruction: message.instruction, attachments: message.attachments } }];
    case 'error':
    case 'warning':
      return [{ type: 'log', content: bridgeError(message.code, message.detail) }];
    default:
      return [message];
  }
}

function statusEvents(status, includeInit) {
  if (!status) return [];
  return [
    ...(includeInit ? [{ type: 'init', ...status }] : []),
    { type: 'status_bar', ...status, cwd: status.workspace, agent: status.active_agent },
  ];
}
