package application

// tiktokConnectPaused gates NEW TikTok connections. Set it back to true if
// TikTok ever revokes or re-reviews the app: authorization links stop working
// for accounts that are not sandbox testers, and both the Telegram bot and the
// web connectors panel then explain the state instead of sending people into a
// flow that fails. Existing connected accounts are untouched either way.
//
// The app was approved (live since 2026-11-30), so connections are open.
const tiktokConnectPaused = false
