package app.actiontunnel

import androidx.compose.runtime.Composable

/** the ASUS router addon's screen. */
@Composable
fun AsusAddon(a: AddonCtx) = AddonPage(a) { GenericAddonBody(a) }
