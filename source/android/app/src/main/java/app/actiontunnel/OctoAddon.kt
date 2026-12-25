package app.actiontunnel

import androidx.compose.runtime.Composable

/** the OctoPrint addon's screen. */
@Composable
fun OctoAddon(a: AddonCtx) = AddonPage(a) { GenericAddonBody(a) }
