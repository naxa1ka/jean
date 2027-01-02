# Notifications

Simple notification system supporting both in-app toasts (Sonner) and native system notifications (MyGo desktop app).

## Quick Start

### Basic Usage

```typescript
import { notify, notifications } from '@/lib/notifications'

// Simple info toast
notify('File saved', 'Successfully saved to disk')

// Specific notification types
notifications.success('Success!', 'Operation completed')
notifications.error('Error', 'Something went wrong')
notifications.warning('Warning', 'Please check your input')
notifications.info('Info', 'Here is some information')

// Native system notification
notify('Update Available', 'Click to install', { native: true })
```

### Available Functions

| Function                            | Description                          |
| ----------------------------------- | ------------------------------------ |
| `notify(title, message?, options?)` | Send notification (toast or native)  |
| `notifications.success()`           | Success toast or native notification |
| `notifications.error()`             | Error toast or native notification   |
| `notifications.info()`              | Info toast or native notification    |
| `notifications.warning()`           | Warning toast or native notification |

## Configuration

### Toast Notifications (Sonner)

- **In-app**: Appear in bottom-right corner
- **Themed**: Automatically adapt to light/dark theme
- **Auto-dismiss**: Default behavior (can be customized)
- **Positioned**: Always visible within app window

### Native System Notifications

- **macOS**: Appear in Notification Center
- **Platform-aware**: Handled by OS notification system
- **Windows activation**: Clicking a notification restores and focuses Jean
- **Permissions**: Automatically request permission when needed
- **Fallback**: Falls back to toast if native notification fails

## Options

```typescript
interface NotificationOptions {
  type?: 'success' | 'error' | 'info' | 'warning' // Notification type
  native?: boolean // Use native notification
  duration?: number // Toast duration (ms, 0 = no auto-dismiss)
}
```

## Examples

### React Component Usage

```typescript
import { notifications } from '@/lib/notifications'

function SaveButton() {
  const handleSave = async () => {
    try {
      await saveFile()
      notifications.success('Saved', 'File saved successfully')
    } catch (error) {
      notifications.error('Save Failed', error.message)
    }
  }

  return <button onClick={handleSave}>Save</button>
}
```

### Command Palette Integration

The notification system includes test commands accessible via the command palette (Cmd+K):

- **Test Success Toast** - Show success toast
- **Test Error Toast** - Show error toast
- **Test Info Toast** - Show info toast
- **Test Warning Toast** - Show warning toast
- **Test Native Success Notification** - Show native notification
- **Test Native Info Notification** - Show native notification with details

### Advanced Usage

```typescript
// Custom duration (5 seconds)
notify('Long message', 'This will stay visible for 5 seconds', {
  duration: 5000,
})

// Persistent toast (no auto-dismiss)
notify('Important', 'This requires manual dismissal', {
  duration: 0,
})

// Native notification with fallback
try {
  await notify('System Alert', 'Check this out', { native: true })
} catch (error) {
  // Automatically falls back to toast notification
  console.log('Native notification failed, showed toast instead')
}
```

## Quiet notifications for orchestrator children

The children of an orchestrator do not disturb the user, except when the user must act or nobody else handles a failure. Normal sessions notify as always.

| Event                            | Child of an orchestrator                          | Orchestrator chat                       |
| -------------------------------- | ------------------------------------------------- | --------------------------------------- |
| Finished                         | silent if an orchestrator will go on, else notify | silent while a child works, else notify |
| Failed                           | silent if a lead gets the result, else notify     | notify                                  |
| Question, permission, plan ready | notify                                            | notify                                  |
| Login error                      | notify                                            | notify                                  |

- One rule decides: `RunEndQuiet` in `internal/chat/store/quiet.go`. On a read error it notifies.
- The answer travels on the event: `chat:done` and `chat:error` carry `quiet: true`. The rule runs when the event is emitted, because the delegation link is disarmed right after the send returns. Do not ask the rule again later. A new emitter of `chat:done` must set the flag (`backend.DoneQuiet`).
- The client only reads the flag (`useStreamingEvents.ts`): a quiet event updates the state, but plays no sound and shows no banner. A server without the flag notifies as before.
- The phone push reads the same flag. Some backends emit `chat:done` before the question or plan is saved, so a quiet finish is dropped only in `send`, after a look at the metadata. If the session waits by then, the push is `Needs your input` or `Plan ready for review`.
- The unread bell has no event, so `UnreadChildren` in the same file decides from saved data. A child is in the bell when it waits for the user, when it failed and no lead got the result, or when it finished and nobody went on after it. The count and the list use the same helper, because the bell waits until they agree. A finished child is still marked as unread in the tabs of its own worktree.
- An armed link proves only that a result was ordered. `LinkOpen` says if it will still come: the user can close a child's question or plan without a new run (skip it, approve it in another session), and then the link stays armed for nothing. Such a child silences nobody and holds no result of its siblings.
- A lead with a held queue (`QueueHoldReason`: the provider rejected its last run, or it was stopped) keeps a result without a turn. It does not count as "gets the result".
- A scheduled wakeup does not count as work: the server only announces it (`chat:wakeup_fired`), and a connected client queues the prompt. Without an open client nothing goes on, so a finish with a pending wakeup notifies.
- Before an orchestrator is removed, `MarkHandledChildrenOpened` marks the children that the bell hides as opened. Without it, all of them would come into the bell as normal sessions.
- An error after partial output, and a login error, are saved as a cancelled run. The lead of an orchestrator's child gets them as `failed` with the error text (`internal/chat/queue/turnerror.go`). Known limit: the bell treats such a run as finished.

## Implementation Details

### Frontend (TypeScript)

- **Location**: `src/lib/notifications.ts`
- **Dependencies**: Sonner for toasts, the `send_native_notification` command for native notifications
- **Error handling**: Automatic fallback from native to toast
- **Logging**: All notification actions are logged via logger utility

### Backend (Go)

- **Command**: `send_native_notification` (`internal/desktop/commands.go`)
- **Implementation**: `mygo.NewNotification` in `internal/desktop/native.go`. A click on the notification brings Jean's window to the front.
- **Platform support**: Desktop only. Web access and mobile get the error `Native notifications are only available in the desktop app`.

## Best Practices

### Titlebar progress indicators

Use a titlebar indicator when a user starts a long operation in a modal and
then minimizes that modal. Keep the process owner mounted, store only the small
cross-component display state in Zustand, and make the indicator restore the
modal. On completion, remove the indicator and show one success or error toast.
Do not use this pattern for an operation that still needs user input.

1. **Choose the right type**: Use toast for in-app feedback, native for system-level alerts
2. **Keep messages concise**: Short titles and clear messages work best
3. **Use appropriate types**: Match notification type to the action result
4. **Handle errors**: The system includes automatic fallback handling
5. **Test both modes**: Use the command palette test commands to verify functionality

## Troubleshooting

### Native Notifications Not Working

1. **Check permissions**: Ensure notification permissions are granted in macOS System Preferences
2. **Check console**: Look for permission request dialogs or error messages
3. **Test fallback**: Native notifications automatically fall back to toasts on failure
4. **Development mode**: Notifications work in both dev and production builds

### Toast Notifications Not Appearing

1. **Check Toaster component**: Ensure `<Toaster />` is rendered in MainWindow
2. **Check theme**: Toasts should adapt to current theme automatically
3. **Check positioning**: Default position is bottom-right

### Command Palette Tests

Use the built-in test commands to verify both toast and native notifications are working correctly:

1. Open command palette (Cmd+K)
2. Search for "notification" or "toast"
3. Run test commands to verify functionality
