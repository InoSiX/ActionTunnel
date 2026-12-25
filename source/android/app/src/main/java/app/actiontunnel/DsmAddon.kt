package app.actiontunnel

import androidx.compose.runtime.Composable

/** the Synology (DSM) addon's screen. */
@Composable
fun DsmAddon(a: AddonCtx) = AddonPage(a) { GenericAddonBody(a) }
