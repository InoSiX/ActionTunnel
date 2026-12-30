package app.actiontunnel

import android.Manifest
import android.content.Context
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.CallLog
import android.provider.ContactsContract
import android.provider.Telephony
import androidx.core.content.ContextCompat
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedOutputStream
import java.io.File
import java.io.OutputStream
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * 0.9.2: what phone backup can copy besides photos and videos. Each kind is a checkbox on the
 * Phone backup screen; [perms] is what Android has to allow for it, and [limit] says plainly
 * what Android does not let any app copy, so the screen can show it next to the checkbox.
 */
enum class BackupKind(val key: String, val label: String, val note: String, val limit: String, val def: Boolean) {
    PHOTOS("photos", "Photos", "Pictures from the camera and other apps.", "", true),
    VIDEOS("videos", "Videos", "", "", true),
    MUSIC("music", "Music and audio", "Songs, recordings and other sound files, in the same folders as on the phone, under Music.", "", false),
    DOCS("docs", "Documents and downloads", "Files in the phone's Documents and Download folders, under Documents.",
        "Needs \"All files access\": Android does not let apps see other apps' documents without it.", false),
    CONTACTS("contacts", "Contacts", "Saved as a .vcf file that any phone, Gmail or Outlook can import.",
        "Only contacts stored on the phone or synced to it; contact photos are included when Android provides them.", false),
    SMS("sms", "Messages (SMS and MMS)", "Saved as an XML file in the format of \"SMS Backup & Restore\", which can put them back on a phone.",
        "RCS chat messages and apps like WhatsApp or Signal keep their messages private: Android does not let other apps read them.", false),
    CALLS("calls", "Call log", "Saved as an XML file (same format), with numbers, dates and durations.", "", false),
    APPS("apps", "Apps", "The installer (APK) of each app you installed, plus a list of all of them with store links.",
        "App data (sign-ins, settings, game progress) is not included: Android keeps every app's data private. Use each app's own backup or Google's for that.", false);

    fun perms(): Array<String> = when (this) {
        PHOTOS -> if (Build.VERSION.SDK_INT >= 33) arrayOf(Manifest.permission.READ_MEDIA_IMAGES) else arrayOf(Manifest.permission.READ_EXTERNAL_STORAGE)
        VIDEOS -> if (Build.VERSION.SDK_INT >= 33) arrayOf(Manifest.permission.READ_MEDIA_VIDEO) else arrayOf(Manifest.permission.READ_EXTERNAL_STORAGE)
        MUSIC -> if (Build.VERSION.SDK_INT >= 33) arrayOf(Manifest.permission.READ_MEDIA_AUDIO) else arrayOf(Manifest.permission.READ_EXTERNAL_STORAGE)
        DOCS, APPS -> emptyArray()
        CONTACTS -> arrayOf(Manifest.permission.READ_CONTACTS)
        SMS -> arrayOf(Manifest.permission.READ_SMS)
        CALLS -> arrayOf(Manifest.permission.READ_CALL_LOG)
    }

    fun on(c: JSONObject) = c.optBoolean(key, def)

    fun allowed(ctx: Context): Boolean = when (this) {
        DOCS -> PhoneFolders.allAccess(ctx)
        APPS -> true
        PHOTOS, VIDEOS, MUSIC -> PhoneFolders.allAccess(ctx) || granted(ctx, perms())
        else -> granted(ctx, perms())
    }

    /** What Android shows before asking, in the app's words (see [Explain]). */
    fun why(): String = when (this) {
        MUSIC -> "Android will ask whether Action Tunnel may read this phone's music and audio files.\n\nPhone backup copies them to the folder you chose in your cluster. Nothing on the phone is changed."
        CONTACTS -> "Android will ask whether Action Tunnel may read your contacts.\n\nPhone backup saves them as a contacts file in the folder you chose in your cluster, and nowhere else."
        SMS -> "Android will ask whether Action Tunnel may read your text messages.\n\nPhone backup saves them as one file in the folder you chose in your cluster, and nowhere else. Action Tunnel never sends texts.\n\nIf Android says the setting is restricted: open the app's info page, tap ⋮ and choose \"Allow restricted settings\", then try again."
        CALLS -> "Android will ask whether Action Tunnel may read your call log.\n\nPhone backup saves it as one file in the folder you chose in your cluster, and nowhere else."
        else -> Explain.MEDIA
    }

    companion object {
        fun granted(ctx: Context, p: Array<String>) = p.all { ContextCompat.checkSelfPermission(ctx, it) == PackageManager.PERMISSION_GRANTED }
        val FILES = listOf(PHOTOS, VIDEOS, MUSIC, DOCS)
    }
}

/** Snapshots of contacts, messages and the call log, written to a file; and the installed apps. */
object PhoneData {
    private fun Context.q(uri: Uri, cols: Array<String>?, sel: String? = null, args: Array<String>? = null, order: String? = null) =
        try { contentResolver.query(uri, cols, sel, args, order) } catch (_: Exception) { null }

    /** A cheap "has anything changed" mark: how many rows and the newest date. */
    private fun mark(ctx: Context, uri: Uri, dateCol: String): String =
        ctx.q(uri, arrayOf(dateCol), order = "$dateCol DESC")?.use { "${it.count}:${if (it.moveToFirst()) it.getLong(0) else 0}" } ?: ""

    fun fingerprint(ctx: Context, k: BackupKind): String = when (k) {
        BackupKind.CONTACTS -> mark(ctx, ContactsContract.Contacts.CONTENT_URI, ContactsContract.Contacts.CONTACT_LAST_UPDATED_TIMESTAMP)
        BackupKind.SMS -> mark(ctx, Telephony.Sms.CONTENT_URI, Telephony.Sms.DATE) + "/" + mark(ctx, Telephony.Mms.CONTENT_URI, Telephony.Mms.DATE)
        BackupKind.CALLS -> mark(ctx, CallLog.Calls.CONTENT_URI, CallLog.Calls.DATE)
        else -> ""
    }

    /** All contacts as one vCard file. Returns how many. */
    fun contacts(ctx: Context, f: File): Int {
        var n = 0
        BufferedOutputStream(f.outputStream()).use { out ->
            ctx.q(ContactsContract.Contacts.CONTENT_URI, arrayOf(ContactsContract.Contacts.LOOKUP_KEY))?.use { cur ->
                while (cur.moveToNext()) {
                    val key = cur.getString(0) ?: continue
                    try {
                        ctx.contentResolver.openInputStream(Uri.withAppendedPath(ContactsContract.Contacts.CONTENT_VCARD_URI, key))?.use { it.copyTo(out); n++ }
                    } catch (_: Exception) {}
                }
            }
        }
        return n
    }

    private val readable = SimpleDateFormat("MMM d, yyyy h:mm:ss a", Locale.US)

    private fun esc(v: String?): String {
        if (v == null) return "null"
        val b = StringBuilder(v.length + 8)
        for (ch in v) when {
            ch == '&' -> b.append("&amp;"); ch == '<' -> b.append("&lt;"); ch == '>' -> b.append("&gt;"); ch == '"' -> b.append("&quot;")
            ch == '\n' -> b.append("&#10;"); ch == '\r' -> b.append("&#13;"); ch == '\t' -> b.append("&#9;")
            ch < ' ' -> {}
            else -> b.append(ch)
        }
        return b.toString()
    }

    private fun OutputStream.w(s: String) = write(s.toByteArray(Charsets.UTF_8))
    private fun attrs(vararg p: Pair<String, Any?>) = p.joinToString(" ") { "${it.first}=\"${esc(it.second?.toString())}\"" }
    private fun android.database.Cursor.str(c: String) = getColumnIndex(c).let { if (it < 0 || isNull(it)) null else getString(it) }
    private fun android.database.Cursor.lng(c: String) = getColumnIndex(c).let { if (it < 0 || isNull(it)) 0L else getLong(it) }

    /** What tells one message or call from another: a short hash, kept to know what is already backed up. */
    private fun key(vararg p: Any?): String = java.security.MessageDigest.getInstance("SHA-256")
        .digest(p.joinToString("|").toByteArray()).take(12).joinToString("") { "%02x".format(it) }

    /**
     * SMS and MMS in the "SMS Backup & Restore" XML layout, leaving out those whose key is in
     * [have]; the keys of those written go to [added]. Returns how many messages.
     */
    fun messages(ctx: Context, f: File, have: Set<String>, added: MutableList<String>): Int {
        var n = 0
        val xmlProlog = "<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>\n<smses "
        val countSlot = "count=\"0\"                       " // fixed 32-byte slot patched in place
        BufferedOutputStream(f.outputStream(), 1 shl 16).use { out ->
            out.w(xmlProlog + countSlot + ">\n")
            ctx.q(Telephony.Sms.CONTENT_URI, null, order = "date ASC")?.use { c ->
                while (c.moveToNext()) {
                    val d = c.lng("date")
                    // sent, waiting and failed are one direction: a text moving between them is not a new one
                    val k = key("s", c.str("address"), d, c.lng("type") in setOf(2L, 4L, 5L, 6L), c.str("body"))
                    if (k in have) continue
                    added += k
                    out.w("  <sms " + attrs("protocol" to (c.str("protocol") ?: "0"), "address" to c.str("address"), "date" to d, "type" to c.lng("type"),
                        "subject" to c.str("subject"), "body" to c.str("body"), "toa" to null, "sc_toa" to null, "service_center" to c.str("service_center"),
                        "read" to c.lng("read"), "status" to (c.str("status") ?: "-1"), "locked" to c.lng("locked"), "date_sent" to c.lng("date_sent"),
                        "sub_id" to (c.str("sub_id") ?: "-1"), "readable_date" to readable.format(Date(d)), "contact_name" to "(Unknown)") + " />\n")
                    n++
                }
            }
            ctx.q(Telephony.Mms.CONTENT_URI, null, order = "date ASC")?.use { c ->
                while (c.moveToNext()) {
                    val id = c.lng("_id"); val d = c.lng("date") * 1000
                    val k = key("m", d, c.lng("msg_box"), c.str("m_id"), c.str("tr_id"))
                    if (k in have) continue
                    added += k
                    val addrs = mutableListOf<Triple<String?, Long, String?>>()
                    ctx.q(Uri.parse("content://mms/$id/addr"), arrayOf("address", "type", "charset"))?.use { a ->
                        while (a.moveToNext()) addrs += Triple(a.getString(0), a.getLong(1), a.getString(2))
                    }
                    // 137 = from, 151 = to: the "address" of the message is the other side, as the restore app expects
                    val box = c.lng("msg_box")
                    val other = addrs.filter { if (box == 1L) it.second == 137L else it.second == 151L }.mapNotNull { it.first }.joinToString("~")
                    out.w("  <mms " + attrs("date" to d, "rr" to c.str("rr"), "sub" to c.str("sub"), "ct_t" to c.str("ct_t"), "read_status" to c.str("read_status"),
                        "seen" to c.lng("seen"), "msg_box" to box, "address" to other, "sub_cs" to c.str("sub_cs"), "resp_st" to c.str("resp_st"),
                        "retr_st" to c.str("retr_st"), "d_tm" to c.str("d_tm"), "text_only" to c.lng("text_only"), "exp" to c.str("exp"), "locked" to c.lng("locked"),
                        "m_id" to c.str("m_id"), "st" to c.str("st"), "retr_txt_cs" to c.str("retr_txt_cs"), "retr_txt" to c.str("retr_txt"), "creator" to c.str("creator"),
                        "date_sent" to c.lng("date_sent"), "read" to c.lng("read"), "m_size" to c.str("m_size"), "rpt_a" to c.str("rpt_a"), "ct_cls" to c.str("ct_cls"),
                        "pri" to c.str("pri"), "sub_id" to (c.str("sub_id") ?: "-1"), "tr_id" to c.str("tr_id"), "resp_txt" to c.str("resp_txt"), "ct_l" to c.str("ct_l"),
                        "m_cls" to c.str("m_cls"), "d_rpt" to c.str("d_rpt"), "v" to c.str("v"), "m_type" to c.str("m_type"),
                        "readable_date" to readable.format(Date(d)), "contact_name" to "(Unknown)") + ">\n    <parts>\n")
                    ctx.q(Uri.parse("content://mms/part"), null, "mid=?", arrayOf(id.toString()), "seq ASC")?.use { p ->
                        while (p.moveToNext()) {
                            val pid = p.lng("_id"); val ct = p.str("ct") ?: ""
                            out.w("      <part " + attrs("seq" to p.lng("seq"), "ct" to ct, "name" to p.str("name"), "chset" to p.str("chset"), "cd" to p.str("cd"),
                                "fn" to p.str("fn"), "cid" to p.str("cid"), "cl" to p.str("cl"), "ctt_s" to p.str("ctt_s"), "ctt_t" to p.str("ctt_t"), "text" to p.str("text")))
                            // pictures, audio and video of the message, inline (base64), as the restore app reads them
                            if (p.str("_data") != null && !ct.startsWith("text/") && ct != "application/smil") {
                                out.w(" data=\"")
                                try {
                                    ctx.contentResolver.openInputStream(Uri.parse("content://mms/part/$pid"))?.use { inp ->
                                        val b64 = android.util.Base64OutputStream(object : OutputStream() {
                                            override fun write(b: Int) = out.write(b)
                                            override fun write(b: ByteArray, off: Int, len: Int) = out.write(b, off, len)
                                        }, android.util.Base64.NO_WRAP)
                                        inp.copyTo(b64); b64.close()
                                    }
                                } catch (_: Exception) {}
                                out.w("\"")
                            }
                            out.w(" />\n")
                        }
                    }
                    out.w("    </parts>\n    <addrs>\n")
                    addrs.forEach { out.w("      <addr " + attrs("address" to it.first, "type" to it.second, "charset" to (it.third ?: "106")) + " />\n") }
                    out.w("    </addrs>\n  </mms>\n")
                    n++
                }
            }
            out.w("</smses>\n")
        }
        // the restore app reads the count from the top element: patch it in place without copying the whole file
        val patched = "count=\"$n\"".padEnd(countSlot.length, ' ')
        java.io.RandomAccessFile(f, "rw").use { raf ->
            raf.seek(xmlProlog.toByteArray(Charsets.UTF_8).size.toLong())
            raf.write(patched.toByteArray(Charsets.UTF_8))
        }
        return n
    }

    /** The call log, in the same app's XML layout. */
    fun calls(ctx: Context, f: File, have: Set<String>, added: MutableList<String>): Int {
        var n = 0
        val sb = StringBuilder()
        ctx.q(CallLog.Calls.CONTENT_URI, null, order = "date ASC")?.use { c ->
            while (c.moveToNext()) {
                val d = c.lng(CallLog.Calls.DATE)
                val k = key("c", c.str(CallLog.Calls.NUMBER), d, c.lng(CallLog.Calls.TYPE), c.lng(CallLog.Calls.DURATION))
                if (k in have) continue
                added += k
                sb.append("  <call ").append(attrs("number" to c.str(CallLog.Calls.NUMBER), "duration" to c.lng(CallLog.Calls.DURATION), "date" to d,
                    "type" to c.lng(CallLog.Calls.TYPE), "presentation" to (c.str(CallLog.Calls.NUMBER_PRESENTATION) ?: "1"),
                    "subscription_id" to c.str(CallLog.Calls.PHONE_ACCOUNT_ID), "post_dial_digits" to (c.str("post_dial_digits") ?: ""),
                    "subscription_component_name" to c.str(CallLog.Calls.PHONE_ACCOUNT_COMPONENT_NAME),
                    "readable_date" to readable.format(Date(d)), "contact_name" to (c.str(CallLog.Calls.CACHED_NAME) ?: "(Unknown)"))).append(" />\n")
                n++
            }
        }
        f.writeText("<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>\n<calls count=\"$n\">\n$sb</calls>\n")
        return n
    }

    data class App(val pkg: String, val label: String, val version: String, val code: Long, val files: List<File>, val installer: String)

    /** Apps the user installed (not those that came with the phone), with their APK files. */
    fun apps(ctx: Context): List<App> {
        val pm = ctx.packageManager
        val list = try { pm.getInstalledPackages(0) } catch (_: Exception) { emptyList() }
        return list.mapNotNull { p ->
            val ai = p.applicationInfo ?: return@mapNotNull null
            if (ai.flags and ApplicationInfo.FLAG_SYSTEM != 0) return@mapNotNull null
            val files = (listOfNotNull(ai.sourceDir) + (ai.splitSourceDirs?.toList() ?: emptyList())).map { File(it) }.filter { it.canRead() }
            if (files.isEmpty()) return@mapNotNull null
            val inst = try {
                if (Build.VERSION.SDK_INT >= 30) pm.getInstallSourceInfo(p.packageName).installingPackageName else @Suppress("DEPRECATION") pm.getInstallerPackageName(p.packageName)
            } catch (_: Exception) { null } ?: ""
            App(p.packageName, ai.loadLabel(pm).toString(), p.versionName ?: "", p.longVersionCode, files, inst)
        }.sortedBy { it.label.lowercase() }
    }

    /** A readable list of the apps, so they can be found again even without the APKs. */
    fun appList(apps: List<App>, f: File): Int {
        val a = JSONArray()
        apps.forEach { x ->
            a.put(JSONObject().put("name", x.label).put("package", x.pkg).put("version", x.version).put("versionCode", x.code)
                .put("installedFrom", x.installer).put("store", "https://play.google.com/store/apps/details?id=${x.pkg}"))
        }
        f.writeText(JSONObject().put("apps", a).toString(2))
        return apps.size
    }
}
