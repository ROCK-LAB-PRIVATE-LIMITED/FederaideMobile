# Fedlite upstream issues

This file tracks engine issues that belong in Fedlite. Record the affected
release, the behavior, and the condition for taking the upstream fix. Update
the Mobile release pin once a verified release includes the fix.

## Late turn writes after a chat switch

**Fixed upstream and adopted in Mobile with `v1.0.53`.** In `v1.0.46`,
a cancelled turn could write partial output into the replacement chat because
it still used the shared session manager. The upstream switch now invalidates
the previous session before clearing or restoring history, cancels the old
batch, and discards paused handoffs.

The release's `TestChatSwitchIsolatesInFlightTurn` and
`TestSwitchDiscardsPausedHandoff` cover the engine behavior. Keep regression
checks against normal, no-memory, restored, and team chats when updating
the release pin.
