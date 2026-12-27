# Changelog

All notable changes to Wirely API are documented here. The project follows
[Semantic Versioning](https://semver.org/) and keeps unreleased work at the top.

## [Unreleased]

## [0.18.28] - 2026-12-26

- Update whatsmeow from `6986d8707c02` to `64f7de68a738` with WhatsApp protocol v1060380832 and device-specific event buffer cleanup.
- Handle native scheduled messages and cancellations from WhatsApp. Only release message content after a successful post or a matching reveal.
- Add scheduling events to webhooks, SSE and activity. Keep pending data encrypted and scheduling notices out of the inbox.

## [0.18.27] - 2026-12-18

- Refresh phone pairing codes when WhatsApp requests an automatic refresh, without sending a second push notification.
- Add authenticated `GET /api/instance/pair` and opt-in `pairing.updated` events over SSE. Pairing codes stay out of webhooks and activity history.
- Report `manual_required` if WhatsApp requires user action or the refresh fails.

## [0.18.26] - 2026-12-18

- Update whatsmeow from `46e3a362c919` to `6986d8707c02` with WhatsApp protocol and binary decoding updates.
- Build with Go 1.27.5 and Node.js 26 LTS. Update the installer and GitHub Actions workflows.
- Update the SQLite driver to 1.64.0, Opus decoder to 0.2.0, and Go networking dependencies.
- Update React to 19.3.1, Vite to 8.4.4, and compatible frontend tooling.

## [0.18.25] - 2026-12-15

- Include the boolean `data.isBotForwarded` in new incoming message events delivered through webhooks, SSE, and activity history.

## [0.18.24] - 2026-12-15

- Update whatsmeow from `189ca997a8a8` to `46e3a362c919`.
- Read the content of bot-forwarded messages through the existing message events.
- Include WhatsApp's group history sharing mode when creating groups.

## [0.18.23] - 2026-12-13

- Expire incoming WhatsApp Status media and thumbnails after 24 hours, including older files identified from the event history.
- Clean up expired files at startup and every hour while Wirely is running.

## [0.18.22] - 2026-12-09

- Respect **Ignore groups** for group message receipts and group message webhooks already in the queue.
- Deduplicate new receipts before publishing to webhooks and SSE, including receipts with overlapping message IDs.

## [0.18.21] - 2026-12-05

- Add an experimental native URL button to `POST /api/send/text`.

## [0.18.20] - 2026-12-04

- Report the direction of live calls from the call creator and connected account.
- Include the media type from WhatsApp call signals when available.

## [0.18.19] - 2026-12-04

- Publish synchronized call logs with media type, duration, and outcome when provided by WhatsApp.
- Show call records under Activity and document the `call.log` webhook.

## [0.18.18] - 2026-12-02

- Add authenticated downloads for message thumbnails and shared group history bundles.
- Expose download links in message events and `history.sync` events. Document both routes in the panel and OpenAPI.

## [0.18.17] - 2026-12-02

- Update whatsmeow from `3fe87b230cba` to `189ca997a8a8`.
- Improve handling of unencrypted files and thumbnails and support group history bundle downloads in the engine.

## [0.18.16] - 2026-11-30

- Generate WhatsApp waveforms from the actual audio in Ogg/Opus voice notes.

## [0.18.15] - 2026-11-29

- Send Ogg/Opus audio with the explicit `audio/ogg; codecs=opus` MIME type for both voice notes and regular audio.
- Detect Opus headers for voice notes and fill the duration from the file when the request omits it. Explicit `duration` values take precedence.

## [0.18.14] - 2026-11-29

- Accept optional `duration` in whole seconds for immediate and queued audio and pass it through to WhatsApp as `AudioMessage.Seconds`.

## [0.18.13] - 2026-11-29

- Require a verified recipient receipt for confirmed WhatsApp delivery and return `deliveryConfirmed` from the message status endpoint.
- Distinguish sender receipts from recipient confirmations in webhooks and the activity panel. Show unconfirmed delivery in the conversation history.

## [0.18.12] - 2026-11-29

- Return `saved` for each `/api/user/info` result based on names in the instance's synced address book, including contacts stored under a known LID.

## [0.18.11] - 2026-11-27

- Update whatsmeow from `19d61352436f` to `3fe87b230cba`, including improvements to retries, media integrity checks, and handling of wrapped messages.
- Use the engine's message unwrapping when extracting text from edits and newsletter posts, preserving the existing API and webhook fields.

## [0.18.10] - 2026-11-19

- Update whatsmeow from `2ecca2c913b9` to `19d61352436f`.
- Include the upstream fix that sends Messenger's Origin and User-Agent headers on media requests.

## [0.18.9] - 2026-11-16

- Update whatsmeow from `c88388f983b4` to `2ecca2c913b9`, align its dependencies, and update WhatsApp protocol definitions to v1054751086.
- Include upstream fixes to app-state key handling, group cache mutation, stream errors after disconnection, and concurrent unified-session checks.
- Include Messenger logout and call notification support in the engine; these changes do not specifically address WhatsApp Business call rejection.

## [0.18.8] - 2026-11-13

- Update whatsmeow from `79dc2a8c33df` to `c88388f983b4`.
- Include upstream context cancellation handling in the socket and verified business names in user information.

## [0.18.7] - 2026-11-09

- Update whatsmeow from `307a2edf117d` to `79dc2a8c33df`.
- Include upstream fixes for message decryption handling, grouped receipts, contact synchronization, group approval state, and concurrent reconnections.
- Correct the sender of history messages in bot chats and improve diagnostics for rejected sender keys.

## [0.18.6] - 2026-11-05

- Update whatsmeow from `54038813c47f` to `307a2edf117d`.
- Improve app-state synchronization handling when the patch MAC is valid but the LTHash does not match, and add diagnostics for synchronization key mismatches.

## [0.18.5] - 2026-11-02

- Update whatsmeow from `5d4657a5c29e` to `54038813c47f`.
- Respect WhatsApp's rate-limit backoff during app-state synchronization, avoiding repeated requests while the limit is active.

## [0.18.4] - 2026-11-01

- Update whatsmeow from `d24d079a3755` to `5d4657a5c29e`, including handshake reconnection, contact deduplication, synchronous app-state acknowledgment, sensitive log redaction, and protocol definitions v1052556849.
- Add privacy-preserving diagnostics for incoming/outgoing raw call signal tags before engine event parsing.
- Process direct `CallOfferNotice` signals as well as `CallOffer` for automatic call rejection, and preserve call notices in activity/webhooks.
- Use the call creator as the rejection/reply recipient, skip outgoing and group calls, and deduplicate repeated signals to prevent repeated replies.
- Bound call rejection and automatic reply execution and log failures instead of silently discarding them. Live rejection still depends on the engine receiving an incoming call signal.

## [0.18.3] - 2026-10-28

- Update whatsmeow from `b2b1e71d45e2` to `d24d079a3755`, including connection-handshake and bot-recipient fixes and the optional unified-session capability.
- Include the engine's new streaming sidecar in outgoing videos, including video Status posts.
- Return HTTP 422 with `code: recipient_not_on_whatsapp`, `retryable: false`, and an actionable message when WhatsApp reports an unregistered recipient; preserve the existing `error` string contract.
- Stop automatic queue retries for confirmed unregistered recipients; keep transient query failures and Brazilian ninth-digit fallback working.
- Document recipient errors in OpenAPI, README, and the PT/EN panel and cover error classification, sending, and queue behavior with regression tests.

## [0.18.2] - 2026-10-21

- Update whatsmeow from `df33a485cc46` to `b2b1e71d45e2` and align its required Go dependencies.
- Include upstream fixes for newsletter live updates and newsletter message forward counts.
- Update WhatsApp protocol definitions to v1050728964 and include the upstream stanza decoder compatibility fix.

## [0.18.1] - 2026-10-20

- Include optional `data.phone` in newly processed incoming WhatsApp message events when the sender's international phone number is known.
- Resolve sender phone numbers from phone JIDs, alternate sender addresses, or the engine's local LID mapping, preserving `from` and `chat`.
- Omit unknown phone numbers instead of exposing LIDs as phones; keep webhook delivery working when mapping lookups fail.
- Document the field in OpenAPI, README, and the PT/EN panel; webhook, SSE, and stored event data share the enriched payload.

## [0.18.0] - 2026-10-20

- Add Bearer-authenticated `POST /api/chats/delete` to delete a chat on the connected WhatsApp account, with optional `deleteMedia` defaulting to false.
- Preserve Wirely's local inbox history, activity records, backups, and media cache; deleting a chat does not revoke messages for other participants or leave groups.
- Document the endpoint and its required/optional fields in OpenAPI, the PT/EN panel, README, PHP SDK, Postman, and Bruno.

## [0.17.8] - 2026-10-15

- Update whatsmeow from `f16f9ca30d6a` to `df33a485cc46`.
- Include the upstream group send permission check fix.
- Include upstream Messenger device-cache invalidation on direct-message participant hash mismatch and internal Go maintenance updates.

## [0.17.7] - 2026-10-14

- Update whatsmeow from `c386243a72ba` to `f16f9ca30d6a` with WhatsApp protocol definitions v1050189019.
- Include upstream connection-failure handling that checks whether `RefreshCAT` is configured before calling it.
- Include upstream support for optional group permission checks and the exported Armadillo application decoder.

## [0.17.6] - 2026-10-08

- Update whatsmeow from `9399289b022b` to `c386243a72ba` with WhatsApp protocol definitions v1049558099.
- Include upstream error events when fetching app-state synchronization data fails.

## [0.17.5] - 2026-10-06

- Fix saving SMTP and Telegram integrations in the panel by excluding read-only credential flags from update requests.
- Preserve saved credentials when password and token fields are left blank.

## [0.17.4] - 2026-10-06

- Update whatsmeow from `8b41cfe6d9c4` to `9399289b022b` with updated WhatsApp protocols, split socket frame fixes, and improved retry receipt handling.
- Adapt blocklist queries and updates to the new upstream API, preserving phone numbers for LID entries and excluding inactive contacts.

## [0.17.3] - 2026-10-01

- Update whatsmeow from `2e338d0ee73d` to `8b41cfe6d9c4` with the latest WhatsApp protocol definitions.
- Include upstream handshake validation, rich-response parsing fixes, prekey signaling, and WASA root-secret persistence for message sending.

## [0.17.2] - 2026-10-01

- Show whether each connected dashboard instance is currently using its configured proxy or the direct VPS route.
- Include `connectionRoute` and proxy fallback state in the administrative instance list without additional panel requests.

## [0.17.1] - 2026-10-01

- Make management copy buttons use a synchronous clipboard event fallback on plain HTTP.
- Only show copy success after the browser actually dispatches and accepts the clipboard event.

## [0.17.0] - 2026-10-01

- Add per-instance automatic proxy recovery with a configurable check interval of at least 60 seconds.
- Allow a finite recovery attempt limit or unlimited attempts with zero.
- Verify real connectivity through HTTP, HTTPS, or SOCKS5 before moving a live instance back from the VPS fallback route.
- Add responsive recovery controls to the bilingual management panel and document them in OpenAPI.

## [0.16.2] - 2026-10-01

- Create restore staging and rollback directories inside the systemd-approved data area.
- Prevent a prepared restore from trapping the service in a restart loop under `ProtectHome=read-only`.
- Prevent the alert integrations screen from crashing before its first saved configuration.

## [0.16.1] - 2026-10-01

- Exclude received-media caches and staged update binaries from safety backups, keeping update backups small and fast.
- Remove interrupted backup staging directories safely at startup and honor cancellation while copying large files.
- Let the update modal survive the expected connection interruption, poll the health endpoint, and reload after the target version starts.
- Flush the accepted update response and allow administrative middleware to finish before systemd activation.

## [0.16.0] - 2026-10-01

- Add encrypted Telegram and SMTP alert integrations to the management panel.
- Allow administrators to select monitored instances independently for each channel and send delivery tests.
- Notify on disconnected, error, logout, and subsequent recovery states without producing false recovery alerts during startup.
- Keep bot tokens and SMTP passwords encrypted with the installation key and out of API responses and logs.
- Fix proxy-guide copy buttons on plain HTTP by providing a clipboard fallback and inline confirmation.

## [0.15.3] - 2026-09-22

- Reconcile the persisted instance status with the live WhatsApp socket before
  returning the dashboard instance list.
- Stop background reconnects for deleted devices and recreate the WhatsApp
  session on the next connect without incorrectly bypassing the configured proxy.
- Stop reconnect attempts cleanly for canceled and already-connected clients.

## [0.15.2] - 2026-09-20

- Recreate the WhatsApp client after external logout instead of reusing a deleted
  device, allowing a new QR code without deleting the Wirely instance.
- Preserve the instance token, configuration and chat history during re-pairing.
- Serialize session recreation and ignore late state updates from retired clients.
- Keep deleted-device errors separate from proxy failures.
- Cover deleted devices, delayed cleanup, concurrent reconnects and QR generation
  with regression tests.

## [0.15.0] - 2026-09-20

- Automatically retry through the VPS direct connection when an instance proxy
  connection attempt fails, preserving the saved proxy configuration.
- Expose the selected connection route and proxy fallback in the status API and
  instance management panel.
- Track keepalive failures and replaced sessions, and log connection transitions
  without exposing proxy credentials.
- Preserve manual disconnect behavior and cancel background reconnects when
  sessions are closed or deleted.
- Add regression tests for proxy failures, direct retries, canceled connections,
  saved configuration, and live socket status.

## [0.14.2] - 2026-09-18

- Documented required and optional body, path, query, and multipart fields
  throughout the panel using the OpenAPI contract as the source of truth.
- Added complete advanced examples to the existing text, media, location, and
  contact endpoints instead of presenting them as replacement routes.
- Fixed the Advanced API copy button fallback inside the documentation dialog.
- Declared the required group JID path parameter on every advanced group route.

## [0.14.1] - 2026-09-18

- Made every Advanced API documentation endpoint selectable, with a description,
  instance-aware cURL example, and copy action.

## [0.14.0] - 2026-09-18

- Authenticated SSE stream with filtering, heartbeat, and reconnect hint.
- Dependency-free PHP 8.1 SDK plus Postman and Bruno collections.
- Consolidated PT/EN documentation and OpenAPI coverage.

## [0.13.0] - 2026-09-18

- Text, image, and video Status/Stories publishing.
- Advanced group descriptions, photos, permissions, join approval, request moderation, and leaving.

## [0.12.0] - 2026-09-18

- Replies, mentions, forwarding, link previews, and view-once image/video.
- Disappearing-message timers, presence APIs/events, and experimental live location.

## [0.11.0] - 2026-09-18

### Added

- Portuguese and English panel localization with a persistent PT/EN selector,
  keeping Portuguese as the default language.
- Updated project screenshots for the English dashboard, instance manager, and
  API documentation.
- Complete newsletter API for creation, metadata and invite lookup, listing,
  message history, and subscription.
- Label editing and reversible label associations for chats and messages.
- Community creation and batch linking or unlinking of participant groups.
- Bearer-authenticated message deletion, text editing, read receipts, and
  persisted delivery-status lookup.
- Chat archive/unarchive, mute, pin, and unpin operations backed by WhatsApp
  app-state synchronization.
- Interactive cURL, Laravel, Node.js, and Python documentation for message and
  chat actions.
- Short `POST /api/auth/login` endpoint for creating administrative sessions,
  with cookie-based examples in the API documentation.
- Complete instance lifecycle API for Bearer-authenticated details, connection,
  disconnection, logout, phone pairing, encrypted proxy configuration, QR Code,
  and status.
- Batch `POST /api/contacts/check` validation for up to 100 WhatsApp numbers.
- Persistent, restart-safe webhook delivery queue with event-ID idempotency.
- Bearer-authenticated webhook test, job status, and delivery-history endpoints.
- Five-attempt webhook retry schedule with `Retry-After` support and delivery
  attempt headers.
- Authenticated download of received image, video, audio, document, and sticker
  content as the original binary or Base64 JSON.
- Complete webhook metadata for received media, locations, contacts, and
  reactions, with attachment storage isolated by instance.
- Automatic cleanup of received media after the 30-day history retention period.
- Send presence simulation with nested `options.presence` and `options.delay`.
- Connection-time `subscribe` and `webhookUrl` configuration with an
  Evolution-compatible `eventString` response.
- Webhook events for history synchronization, calls, contacts, labels, and
  newsletters.

### Changed

- Administrative and panel endpoints now use the concise `/api/` prefix across
  the server, frontend, OpenAPI, and documentation.
- Instance cards now show only the creation date, without exposing the internal
  WhatsApp engine name.
- Secondary actions in the instance management modal now have visible button
  surfaces, borders, and hover states instead of looking like plain text.
- The update status card and modal now use green when the system is current and
  red when a newer version is available.
- The proxy manager now includes an expandable Windows SSH tunnel assistant
  that generates personalized PowerShell, VPS test, and SOCKS5 configuration commands.
- The dashboard now performs a fresh update check when it opens, refreshes the
  status automatically every five minutes, and rechecks when the update modal opens.
- The Windows proxy assistant now contains long commands inside its card and
  wraps them cleanly instead of shifting and clipping the management modal.

## [0.9.0] - 2026-09-17

### Added

- Location, contact, poll, and reaction sending.
- Group creation, lookup, participant administration, invite rotation, and join.
- WhatsApp profile, photo, about, and privacy management.
- Persistent login lockout, per-instance API rate limiting, and admin auditing.
- Automatic local backups, panel restore workflow, and pre-restore safety backup.
- Prometheus metrics, operational alerts, and structured JSON logs.
- Complete OpenAPI coverage for public and administrative routes.
- CI, release automation, security policy, contribution guide, and MIT license.

### Changed

- The public media contract uses only `POST /api/send/media`, with the media
  kind selected through `type`.
- Each instance continues to own a single webhook configuration.

[Unreleased]: https://github.com/romariosribeiro/wirely-api/compare/v0.18.28...HEAD
[0.18.28]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.28
[0.18.27]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.27
[0.18.26]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.26
[0.18.25]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.25
[0.18.24]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.24
[0.18.23]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.23
[0.18.22]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.22
[0.18.21]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.21
[0.18.20]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.20
[0.18.19]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.19
[0.18.18]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.18
[0.18.17]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.17
[0.18.16]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.16
[0.18.15]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.15
[0.18.14]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.14
[0.18.13]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.13
[0.18.12]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.12
[0.18.11]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.11
[0.18.10]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.10
[0.18.9]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.9
[0.18.8]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.8
[0.18.7]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.7
[0.18.6]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.6
[0.18.5]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.5
[0.18.4]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.4
[0.18.3]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.3
[0.18.2]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.2
[0.18.1]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.1
[0.18.0]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.18.0
[0.17.8]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.17.8
[0.17.7]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.17.7
[0.17.6]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.17.6
[0.17.5]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.17.5
[0.17.4]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.17.4
[0.17.3]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.17.3
[0.17.2]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.17.2
[0.17.1]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.17.1
[0.17.0]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.17.0
[0.16.2]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.16.2
[0.16.1]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.16.1
[0.16.0]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.16.0
[0.15.3]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.15.3
[0.15.2]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.15.2
[0.15.1]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.15.1
[0.15.0]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.15.0
[0.14.2]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.14.2
[0.14.1]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.14.1
[0.14.0]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.14.0
[0.13.0]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.13.0
[0.12.0]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.12.0
[0.11.0]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.11.0
[0.9.0]: https://github.com/romariosribeiro/wirely-api/releases/tag/v0.9.0
