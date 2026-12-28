package app.actiontunnel

import org.json.JSONObject

/**
 * What a scanned QR code is, told from its shape, so a wrong one can be named. Only the kind is
 * ever shown: many of these codes hold keys or passwords. The web UI has the same list (core.js).
 */
object QrKinds {
    enum class Kind(val got: String) {
        PAIR("a phone pairing code"),
        SIGNIN("a sign-in code"),
        JOIN("a join code for a PC or agent"),
        RECOVERY("the code on the recovery card (keep it private)"),
        INVITE("a sign-in link from Deployment"),
        DOWNLOAD("a download link for the Action Tunnel installer"),
        GUEST("a guest link (to watch, chat or play as a guest)"),
        TOTP("a two-factor code for an authenticator app"),
        WIFI("a Wi-Fi network code"),
        VPN("a VPN (WireGuard) setup code"),
        WEB("a web address"),
        OTHER("not an Action Tunnel code"),
    }

    fun kind(text: String): Kind {
        val t = text.trim()
        fun starts(p: String) = t.startsWith(p, ignoreCase = true)
        if (t.startsWith("AT1|") || starts("actiontunnel:")) return Kind.PAIR
        if (t.startsWith("atsignin:")) return Kind.SIGNIN
        if (starts("ATRK1|")) return Kind.RECOVERY
        if (t.startsWith("{")) try {
            val o = JSONObject(t)
            if (o.optString("at") == "join") return Kind.JOIN
            if ((o.has("c") || o.has("code")) && (o.has("a") || o.has("addr") || o.has("addrs"))) return Kind.PAIR
        } catch (_: Exception) { }
        if (starts("otpauth:") || starts("otpauth-migration:")) return Kind.TOTP
        if (starts("WIFI:")) return Kind.WIFI
        if (t.startsWith("[Interface]")) return Kind.VPN
        if (starts("http://") || starts("https://")) return when {
            t.contains("#/qrlogin/") -> Kind.SIGNIN
            t.contains("#/invite/") -> Kind.INVITE
            t.contains("/api/deploy/dl?") -> Kind.DOWNLOAD
            Regex("^https?://[^/?#]+/(guest(/(watch|chat|play|usb))?|voice)([?#].*)?$", RegexOption.IGNORE_CASE).matches(t) -> Kind.GUEST
            else -> Kind.WEB
        }
        return Kind.OTHER
    }

    private fun scanned(text: String): String {
        val k = kind(text)
        if (k == Kind.OTHER) return "That is ${k.got}."
        val host = if (k == Kind.WEB) text.trim().substringAfter("://").takeWhile { it !in "/?#" }.substringAfterLast('@') else ""
        return "You scanned ${k.got}${if (host.isEmpty()) "" else " ($host)"}."
    }

    /** For the pairing screen, given something that is not a pairing code. */
    fun needPairing(text: String) = scanned(text) + " You need a pairing code. On a PC, open Admin › Devices › Pair a phone. " +
        "On a phone that is already paired, open the profile menu › Pair a device (QR code)." +
        (if (kind(text) == Kind.SIGNIN) " Scan the sign-in code after this phone is paired." else "")

    /** For the sign-in screen, given something that is not a sign-in code. */
    fun needSignin(text: String) = scanned(text) + (if (kind(text) == Kind.PAIR) " This phone is already paired." else "") +
        " You need a sign-in code. The master or an administrator makes one under Deployment › QR codes › Sign in as a user, " +
        "or with the QR button beside your account in Admin › Users. On a phone that is signed in, open the profile menu › Sign-in (QR code)."
}
