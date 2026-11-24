package application

// tiktokConnectPaused pauses NEW TikTok connections while TikTok reviews the
// app: authorization links cannot work for accounts that are not sandbox
// testers, so both the Telegram bot and the web connectors panel explain the
// state instead of sending people into a flow that fails.
//
// Existing connected accounts are untouched — this only gates new
// authorizations. Flip to false (and redeploy) once TikTok approves the app;
// no other change is needed.
const tiktokConnectPaused = true
