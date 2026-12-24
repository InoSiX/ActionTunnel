package app.actiontunnel

import android.Manifest
import android.app.PendingIntent
import android.app.Service
import android.app.role.RoleManager
import android.content.BroadcastReceiver
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.IBinder
import android.provider.CallLog
import android.provider.MediaStore
import android.provider.Settings
import android.provider.Telephony
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.app.NotificationCompat
import androidx.core.content.FileProvider
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONObject
import org.xmlpull.v1.XmlPullParser
import java.io.File
import java.io.OutputStream
import java.util.concurrent.ConcurrentHashMap

/**
 * 0.9.4: puts a phone backup back on a phone (this one, or a new phone restoring the old one's
 * backup). Nothing on the phone is replaced or removed: what is already there is skipped.
 *  - call log: written straight into the phone's call log (needs "call log" permission);
 *  - texts (SMS and MMS): Android lets only the default messaging app write them, so Action
 *    Tunnel asks to be it for the restore, then opens the default apps screen to switch back;
 *  - contacts: the .vcf is handed to the phone's Contacts app, which imports it;
 *  - apps: each APK goes to Android's installer, which asks once per app;
 *  - photos, videos, music, documents: copied into the phone's own folders.
 */
object PhoneRestore {
    var running by mutableStateOf(false)
    var progress by mutableStateOf("")
    var result by mutableStateOf("")

    val KINDS = listOf("calls", "sms", "contacts", "apps", "photos", "videos", "music", "docs")
    fun label(k: String) = when (k) {
        "calls" -> "Call log"; "sms" -> "Messages (SMS and MMS)"; "contacts" -> "Contacts"; "apps" -> "Apps"
        "photos" -> "Photos"; "videos" -> "Videos"; "music" -> "Music and audio"; else -> "Documents and downloads"
    }
    fun note(k: String) = when (k) {
        "calls" -> "Added to the phone's call log. Calls already there are skipped."
        "sms" -> "Android lets only the messaging app write texts, so Action Tunnel asks to be the messaging app for a moment. When it is done, pick your usual messaging app again on the screen that opens."
        "contacts" -> "Your Contacts app imports them and asks which account to save them to. Contacts already on the phone may show up twice; the Contacts app can merge them."
        "apps" -> "Android asks once for each app. App data and sign-ins are not in the backup."
        "photos", "videos" -> "Copied into the phone's gallery folders (DCIM). Files already on the phone are skipped."
        "music" -> "Copied to the Music folder. Files already on the phone are skipped."
        else -> "Copied to the Documents and Download folders. Needs \"All files access\" for files that are not pictures, videos or music."
    }

    private fun str(v: String?) = v?.takeIf { it.isNotEmpty() && it != "null" }

    /** Waits until the person has left the app for another screen and come back (or a long while). */
    private suspend fun awayAndBack() {
        withTimeoutOrNull(4000) { while (AppState.foreground) delay(150) }
        withTimeoutOrNull(30 * 60_000L) { while (!AppState.foreground) delay(300) }
        delay(400)
    }

    /** Waits until the app is in front, so Android lets it open its next screen. */
    private suspend fun inFront() { withTimeoutOrNull(30 * 60_000L) { while (!AppState.foreground) delay(300) } }

    private suspend fun download(loc: String, out: OutputStream) = withContext(Dispatchers.IO) {
        val c = AppState.conn ?: throw Exception("Not signed in to a cluster")
        c.rawGet("/api/fs/read?loc=${enc(loc)}").use { r ->
            if (!r.isSuccessful) throw ApiError(r.code, r.body?.string()?.let { s -> try { JSONObject(s).s("error") } catch (_: Exception) { s } } ?: "download failed")
            r.body!!.byteStream().use { it.copyTo(out, 1 shl 16) }
        }
    }

    private suspend fun downloadFile(ctx: Context, loc: String, name: String): File {
        val dir = File(ctx.cacheDir, "view").apply { mkdirs() }
        val f = File(dir, name)
        f.outputStream().use { download(loc, it) }
        return f
    }

    /** The newest dated copy of contacts in the backup. */
    private suspend fun newestContacts(dst: String): String? {
        val r = AppState.api("GET", "/api/phonebackup/items?loc=${enc(dst)}&kind=contacts&n=1")
        val f = r.s("file").ifEmpty { return null }
        return "$dst/Contacts/$f"
    }

    /** Every messages or call log file of the backup, newest first: each holds what was new then. */
    private suspend fun allFiles(dst: String, folder: String): List<String> = try {
        AppState.api("GET", "/api/fs/list?loc=${enc("$dst/$folder")}").a("entries").objs().map { it.s("name") }
            .filter { it.startsWith("$folder ") && it.endsWith(".xml") }.sortedDescending().map { "$dst/$folder/$it" }
    } catch (e: kotlinx.coroutines.CancellationException) { throw e }
    catch (_: Exception) { emptyList() } // no such folder

    /** Every file of a kind in the backup (paths relative to it). */
    private suspend fun listAll(dst: String, kind: String): List<JSONObject> {
        val out = mutableListOf<JSONObject>()
        var off = 0
        while (true) {
            val r = AppState.api("GET", "/api/phonebackup/items?loc=${enc(dst)}&kind=$kind&n=1000&off=$off")
            val l = r.a("items").objs()
            out += l; off += l.size
            if (l.isEmpty() || off >= r.optInt("total")) break
        }
        return out
    }

    private suspend fun say(s: String) = withContext(Dispatchers.Main) { progress = s; KeepAlive.backup = s }
    private val main = android.os.Handler(android.os.Looper.getMainLooper())
    private fun sayNow(s: String) { main.post { progress = s; KeepAlive.backup = s } }

    suspend fun run(ctx: Context, dst: String, kinds: Set<String>, apps: Set<String>?): String {
        if (running) return "A restore is already running"
        withContext(Dispatchers.Main) { running = true; result = ""; KeepAlive.hold(ctx) }
        val notes = mutableListOf<String>()
        try {
            for (k in KINDS.filter { it in kinds }) {
                say("Restoring ${label(k).lowercase()}…")
                try {
                    when (k) {
                        "calls" -> notes += calls(ctx, dst)
                        "sms" -> notes += messages(ctx, dst)
                        "contacts" -> notes += contacts(ctx, dst)
                        "apps" -> notes += installApps(ctx, dst, apps)
                        else -> notes += files(ctx, dst, k)
                    }
                } catch (e: kotlinx.coroutines.CancellationException) { throw e }
                catch (e: Exception) { notes += "${label(k).lowercase()} failed: ${e.message ?: ""}" }
            }
        } finally {
            KeepAlive.release()
            withContext(kotlinx.coroutines.NonCancellable + Dispatchers.Main) { running = false; progress = ""; KeepAlive.backup = "" }
        }
        val msg = notes.joinToString(" · ").ifEmpty { "Nothing to restore" }
        withContext(Dispatchers.Main) { result = msg }
        return msg
    }

    // ---------- call log ----------

    private suspend fun calls(ctx: Context, dst: String): String {
        val perms = arrayOf(Manifest.permission.READ_CALL_LOG, Manifest.permission.WRITE_CALL_LOG)
        if (!BackupKind.granted(ctx, perms)) {
            inFront()
            if (!Explain.ask("Call log", "Android will ask whether Action Tunnel may read and add to your call log.\n\nRestore adds the calls from the backup; calls already on the phone are skipped.\n\nIf Android says the setting is restricted: open the app's info page, tap ⋮ and choose \"Allow restricted settings\", then try again.")) return "call log skipped"
            if (Act.perms?.invoke(perms) != true) return "call log not allowed"
        }
        val locs = allFiles(dst, "Call log").ifEmpty { return "no call log in the backup" }
        return withContext(Dispatchers.IO) {
            val cr = ctx.contentResolver
            val have = HashSet<String>()
            cr.query(CallLog.Calls.CONTENT_URI, arrayOf(CallLog.Calls.NUMBER, CallLog.Calls.DATE), null, null, null)?.use { c ->
                while (c.moveToNext()) have += "${c.getString(0)}|${c.getLong(1)}"
            }
            // counted once, however many files hold them
            val onPhone = HashSet(have); val there = HashSet<String>()
            val batch = mutableListOf<ContentValues>()
            var added = 0
            fun flush() { if (batch.isNotEmpty()) { added += cr.bulkInsert(CallLog.Calls.CONTENT_URI, batch.toTypedArray()); batch.clear() } }
            for (loc in locs) {
                val f = downloadFile(ctx, loc, "restore-calls.xml")
                try {
                    parseEach(f, "call") { a ->
                        val num = a["number"] ?: ""
                        val date = a["date"]?.toLongOrNull() ?: return@parseEach
                        if (!have.add("$num|$date")) { if ("$num|$date" in onPhone) there += "$num|$date"; return@parseEach }
                        batch += ContentValues().apply {
                            put(CallLog.Calls.NUMBER, num); put(CallLog.Calls.DATE, date)
                            put(CallLog.Calls.DURATION, a["duration"]?.toLongOrNull() ?: 0L)
                            put(CallLog.Calls.TYPE, a["type"]?.toIntOrNull() ?: CallLog.Calls.INCOMING_TYPE)
                            put(CallLog.Calls.NUMBER_PRESENTATION, a["presentation"]?.toIntOrNull() ?: CallLog.Calls.PRESENTATION_ALLOWED)
                            str(a["contact_name"])?.takeIf { it != "(Unknown)" }?.let { put(CallLog.Calls.CACHED_NAME, it) }
                            put(CallLog.Calls.NEW, 0); put(CallLog.Calls.IS_READ, 1)
                        }
                        if (batch.size >= 300) flush()
                    }
                } finally { f.delete() }
            }
            flush()
            "$added calls added" + if (there.isNotEmpty()) " (${there.size} already there)" else ""
        }
    }

    /** Reads each <[tag] …/> of an "SMS Backup & Restore" file; [nested] are read inside it (MMS parts and addresses). */
    private fun parse(f: File, tag: String, nested: Set<String> = emptySet(), each: (Map<String, String>, List<Pair<String, Map<String, String>>>) -> Unit) {
        val p = android.util.Xml.newPullParser()
        p.setFeature(XmlPullParser.FEATURE_PROCESS_NAMESPACES, false)
        f.inputStream().buffered(1 shl 16).use { inp ->
            p.setInput(inp, "UTF-8")
            var cur: Map<String, String>? = null; var curTag = ""
            val inner = mutableListOf<Pair<String, Map<String, String>>>()
            while (true) {
                when (p.next()) {
                    XmlPullParser.END_DOCUMENT -> break
                    XmlPullParser.START_TAG -> {
                        val a = (0 until p.attributeCount).associate { p.getAttributeName(it) to p.getAttributeValue(it) }
                        if (cur == null && (p.name == tag || (tag == "*" && (p.name == "sms" || p.name == "mms")))) { cur = a; curTag = p.name; inner.clear() }
                        else if (cur != null && p.name in nested) inner += p.name to a
                    }
                    XmlPullParser.END_TAG -> if (cur != null && p.name == curTag) {
                        each(cur + ("#" to curTag), inner.toList()); cur = null
                    }
                }
            }
        }
    }
    private fun parseEach(f: File, tag: String, each: (Map<String, String>) -> Unit) = parse(f, tag, emptySet()) { a, _ -> each(a) }

    // ---------- texts ----------

    /** True while Action Tunnel is the messaging app for a restore: texts that arrive meanwhile are saved by [SmsDeliverReceiver]. */
    fun isDefaultSms(ctx: Context) = Telephony.Sms.getDefaultSmsPackage(ctx) == ctx.packageName

    private val SENT = setOf(2, 4, 5, 6)

    private suspend fun messages(ctx: Context, dst: String): String {
        val locs = allFiles(dst, "Messages").ifEmpty { return "no messages in the backup" }
        val prev = Telephony.Sms.getDefaultSmsPackage(ctx)
        val prevName = prev?.let { try { ctx.packageManager.getApplicationLabel(ctx.packageManager.getApplicationInfo(it, 0)).toString() } catch (_: Exception) { null } } ?: "your messaging app"
        if (!isDefaultSms(ctx)) {
            inFront()
            if (!Explain.ask("Messages", "Android lets only the messaging app put texts on the phone. Android will ask whether Action Tunnel may be the messaging app while it restores them.\n\n" +
                    "Texts that arrive meanwhile are kept. When it is done, the default apps screen opens: choose $prevName again.\n\n" +
                    "If Android says the setting is restricted: open the app's info page, tap ⋮ and choose \"Allow restricted settings\", then try again.")) return "messages skipped"
            val rm = ctx.getSystemService(RoleManager::class.java)
            if (rm == null || !rm.isRoleAvailable(RoleManager.ROLE_SMS)) return "this phone has no messaging app setting"
            Act.activity?.invoke(rm.createRequestRoleIntent(RoleManager.ROLE_SMS))
            if (!isDefaultSms(ctx)) return "messages not restored: Action Tunnel was not made the messaging app"
        }
        val r = withContext(Dispatchers.IO) { writeMessages(ctx, locs) }
        // give the messaging app back
        if (prev != null && prev != ctx.packageName) {
            inFront()
            Explain.ask("Switch back to $prevName", "Texts are restored. On the next screen, open the messaging (SMS) app setting and choose $prevName again, so new texts go there.", "Open the setting")
            try { ctx.startActivity(Intent(Settings.ACTION_MANAGE_DEFAULT_APPS_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)); awayAndBack() } catch (_: Exception) {}
        }
        return r
    }

    private suspend fun writeMessages(ctx: Context, locs: List<String>): String {
        val cr = ctx.contentResolver
        val have = HashSet<String>()
        cr.query(Telephony.Sms.CONTENT_URI, arrayOf("address", "date", "type"), null, null, null)?.use { c ->
            while (c.moveToNext()) have += "s|${c.getString(0)}|${c.getLong(1)}|${c.getInt(2) in SENT}"
        }
        cr.query(Telephony.Mms.CONTENT_URI, arrayOf("date", "msg_box"), null, null, null)?.use { c ->
            while (c.moveToNext()) have += "m|${c.getLong(0)}|${c.getInt(1)}"
        }
        val onPhone = HashSet(have); val there = HashSet<String>() // counted once, however many files hold them
        var sms = 0; var mms = 0; var failed = 0; var seen = 0
        val batch = mutableListOf<ContentValues>()
        fun flush() { if (batch.isNotEmpty()) { sms += cr.bulkInsert(Telephony.Sms.CONTENT_URI, batch.toTypedArray()); batch.clear() } }
        val smsCols = listOf("address", "subject", "body", "service_center")
        val smsNums = listOf("date", "date_sent", "type", "read", "status", "locked", "protocol", "sub_id")
        val mmsCols = listOf("sub", "sub_cs", "ct_t", "ct_l", "ct_cls", "m_id", "tr_id", "m_cls", "creator", "retr_txt")
        val mmsNums = listOf("date_sent", "msg_box", "read", "text_only", "exp", "pri", "rr", "read_status", "locked", "st", "d_rpt", "retr_st", "resp_st",
            "m_type", "v", "m_size", "d_tm", "rpt_a", "retr_txt_cs", "sub_id")
        val partCols = listOf("ct", "name", "chset", "cd", "fn", "cid", "cl", "ctt_s", "ctt_t", "text")
        for (loc in locs) {
            val f = downloadFile(ctx, loc, "restore-sms.xml")
            try {
                parse(f, "*", setOf("part", "addr")) { a, inner ->
                    if (++seen % 200 == 0) sayNow("Messages: $seen read, ${sms + mms + batch.size} added…")
                    if (a["#"] == "sms") {
                        val key = "s|${a["address"]}|${a["date"]}|${a["type"]?.toIntOrNull() in SENT}"
                        if (!have.add(key)) { if (key in onPhone) there += key; return@parse }
                        batch += ContentValues().apply {
                            smsCols.forEach { c -> str(a[c])?.let { put(c, it) } }
                            smsNums.forEach { c -> str(a[c])?.toLongOrNull()?.let { put(c, it) } }
                            put("seen", 1)
                        }
                        if (batch.size >= 300) flush()
                        return@parse
                    }
                    // MMS: the backup keeps the date in milliseconds, the phone in seconds
                    val date = (str(a["date"])?.toLongOrNull() ?: return@parse) / 1000
                    val box = str(a["msg_box"])?.toIntOrNull() ?: 1
                    if (!have.add("m|$date|$box")) { if ("m|$date|$box" in onPhone) there += "m|$date|$box"; return@parse }
                    try {
                        val others = (str(a["address"]) ?: "").split('~').map { it.trim() }.filter { it.isNotEmpty() && it != "insert-address-token" }.toSet()
                        val thread = Telephony.Threads.getOrCreateThreadId(ctx, others.ifEmpty { setOf("unknown") })
                        val v = ContentValues().apply {
                            mmsCols.forEach { c -> str(a[c])?.let { put(c, it) } }
                            mmsNums.forEach { c -> str(a[c])?.toLongOrNull()?.let { put(c, it) } }
                            put("date", date); put("thread_id", thread); put("seen", 1)
                        }
                        val uri = cr.insert(Telephony.Mms.CONTENT_URI, v) ?: throw Exception("not saved")
                        val id = uri.lastPathSegment ?: throw Exception("not saved")
                        for ((t, pa) in inner) {
                            if (t == "addr") {
                                cr.insert(Uri.parse("content://mms/$id/addr"), ContentValues().apply {
                                    put("address", str(pa["address"]) ?: ""); put("type", str(pa["type"])?.toIntOrNull() ?: 151)
                                    put("charset", str(pa["charset"])?.toIntOrNull() ?: 106); put("msg_id", id)
                                })
                            } else {
                                val pv = ContentValues().apply {
                                    partCols.forEach { c -> str(pa[c])?.let { put(c, it) } }
                                    str(pa["seq"])?.toIntOrNull()?.let { put("seq", it) }
                                    put("mid", id)
                                }
                                val pu = cr.insert(Uri.parse("content://mms/$id/part"), pv) ?: continue
                                str(pa["data"])?.let { d -> cr.openOutputStream(pu)?.use { it.write(android.util.Base64.decode(d, android.util.Base64.DEFAULT)) } }
                            }
                        }
                        mms++
                    } catch (_: Exception) { failed++ }
                }
            } finally { f.delete() }
        }
        flush()
        return listOfNotNull("${sms + mms} messages added", if (there.isNotEmpty()) "${there.size} already there" else null, if (failed > 0) "$failed could not be added" else null).joinToString(", ")
    }

    // ---------- contacts ----------

    private suspend fun contacts(ctx: Context, dst: String): String {
        val loc = newestContacts(dst) ?: return "no contacts in the backup"
        val f = downloadFile(ctx, loc, "Contacts.vcf")
        inFront()
        val u = FileProvider.getUriForFile(ctx, ctx.packageName + ".files", f)
        val i = Intent(Intent.ACTION_VIEW).setDataAndType(u, "text/x-vcard").addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        return try {
            ctx.startActivity(Intent.createChooser(i, "Import contacts with").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            awayAndBack()
            "contacts handed to the Contacts app"
        } catch (_: Exception) { "no app on this phone imports contacts files" }
    }

    // ---------- apps ----------

    val installs = ConcurrentHashMap<Int, CompletableDeferred<Pair<Boolean, String>>>()

    /** The apps in the backup that are not on this phone: package to (name, APK files). */
    suspend fun missingApps(ctx: Context, dst: String): List<Triple<String, String, List<String>>> {
        val pm = ctx.packageManager
        val byPkg = mutableMapOf<String, Pair<String, MutableMap<String, Pair<Long, MutableList<String>>>>>()
        for (f in listAll(dst, "apk")) {
            val parts = f.s("path").split('/')
            if (parts.size < 4) continue
            val dir = parts[1]; val i = dir.lastIndexOf(" (")
            if (i < 0 || !dir.endsWith(")")) continue
            val pkg = dir.substring(i + 2, dir.length - 1)
            val vers = byPkg.getOrPut(pkg) { dir.substring(0, i) to mutableMapOf() }.second
            val v = vers.getOrPut(parts[2]) { 0L to mutableListOf() }
            vers[parts[2]] = maxOf(v.first, f.l("mod")) to v.second.apply { add(f.s("path")) }
        }
        return byPkg.mapNotNull { (pkg, x) ->
            val installed = try { pm.getPackageInfo(pkg, 0); true } catch (_: Exception) { false }
            if (installed) null else Triple(pkg, x.first, x.second.values.maxByOrNull { it.first }!!.second.toList())
        }.sortedBy { it.second.lowercase() }
    }

    private suspend fun installApps(ctx: Context, dst: String, only: Set<String>?): String {
        val list = missingApps(ctx, dst).filter { only == null || it.first in only }
        if (list.isEmpty()) return "apps: all already on the phone"
        if (!ctx.packageManager.canRequestPackageInstalls()) {
            inFront()
            if (!Explain.ask("Installing apps", "Android needs your OK once before Action Tunnel can install apps. Turn on \"Allow from this source\" on the next screen, then come back.", "Open the setting")) return "apps skipped"
            ctx.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + ctx.packageName)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            awayAndBack()
            if (!ctx.packageManager.canRequestPackageInstalls()) return "apps not restored: installing apps was not allowed"
        }
        var ok = 0; var no = 0; var last = ""
        val pi = ctx.packageManager.packageInstaller
        for ((i, a) in list.withIndex()) {
            val (pkg, name, files) = a
            say("App ${i + 1} of ${list.size}: $name")
            try {
                inFront()
                val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply { setAppPackageName(pkg) }
                val id = pi.createSession(params)
                val done = CompletableDeferred<Pair<Boolean, String>>().also { installs[id] = it }
                try {
                    pi.openSession(id).use { s ->
                        for (p in files) s.openWrite(p.substringAfterLast('/'), 0, -1).use { out -> download("$dst/$p", out); s.fsync(out) }
                        val flags = PendingIntent.FLAG_UPDATE_CURRENT or (if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0)
                        val cb = PendingIntent.getBroadcast(ctx, id, Intent(ctx, RestoreInstallReceiver::class.java).setPackage(ctx.packageName).putExtra("sid", id), flags)
                        s.commit(cb.intentSender)
                    }
                    val r = withTimeoutOrNull(10 * 60_000L) { done.await() } ?: (false to "no answer")
                    if (r.first) ok++ else { no++; last = r.second }
                } finally { installs.remove(id) }
            } catch (e: kotlinx.coroutines.CancellationException) { throw e }
            catch (e: Exception) { no++; last = e.message ?: "" }
        }
        return listOfNotNull("$ok apps installed", if (no > 0) "$no not installed" + (if (last.isNotEmpty()) " ($last)" else "") else null).joinToString(", ")
    }

    // ---------- files ----------

    private val IMG_TOP = setOf("DCIM", "Pictures")
    private val VID_TOP = setOf("DCIM", "Movies", "Pictures")

    private fun mime(name: String) = android.webkit.MimeTypeMap.getSingleton().getMimeTypeFromExtension(name.substringAfterLast('.', "").lowercase()) ?: "application/octet-stream"

    /** Where a file of the backup goes on the phone: (collection, folder like "DCIM/Camera"). */
    private fun target(kind: String, path: String, name: String): Pair<Uri, String> {
        val dirs = path.split('/').dropLast(1).filter { it.isNotEmpty() && it != "." && it != ".." }
        val mt = mime(name)
        return when (kind) {
            "music" -> MediaStore.Audio.Media.EXTERNAL_CONTENT_URI to (listOf("Music") + dirs.drop(1)).joinToString("/")
            "docs" -> {
                val rest = dirs.drop(1)
                if (rest.firstOrNull().equals("Download", true)) MediaStore.Downloads.EXTERNAL_CONTENT_URI to (listOf("Download") + rest.drop(1)).joinToString("/")
                else MediaStore.Files.getContentUri("external") to (listOf("Documents") + rest).joinToString("/")
            }
            else -> {
                val video = mt.startsWith("video/") || kind == "videos"
                val coll = if (video) MediaStore.Video.Media.EXTERNAL_CONTENT_URI else MediaStore.Images.Media.EXTERNAL_CONTENT_URI
                val top = dirs.firstOrNull()
                when {
                    // "Same as the phone" layout: back where it was
                    top != null && top in (if (video) VID_TOP else IMG_TOP) -> coll to dirs.joinToString("/")
                    // year/month layout (all digits): the camera roll
                    dirs.isEmpty() || dirs.all { d -> d.all { it.isDigit() } } -> coll to "DCIM/Restored"
                    else -> coll to (if (video) "Movies/" else "Pictures/") + dirs.last()
                }
            }
        }
    }

    private suspend fun files(ctx: Context, dst: String, kind: String): String {
        // the read permission tells what is already on the phone, so nothing is copied twice
        val bk = when (kind) { "photos" -> BackupKind.PHOTOS; "videos" -> BackupKind.VIDEOS; "music" -> BackupKind.MUSIC; else -> BackupKind.DOCS }
        if (!bk.allowed(ctx)) {
            inFront()
            when (bk) {
                BackupKind.DOCS -> { PhoneFolders.askAllAccess(ctx); awayAndBack() }
                BackupKind.PHOTOS, BackupKind.VIDEOS -> Act.media?.invoke()
                else -> if (Explain.ask(bk.label, bk.why())) Act.perms?.invoke(bk.perms())
            }
        }
        val items = listAll(dst, kind)
        if (items.isEmpty()) return "no ${label(kind).lowercase()} in the backup"
        val cr = ctx.contentResolver
        val all = PhoneFolders.allAccess(ctx)
        val have = HashSet<String>()
        withContext(Dispatchers.IO) {
            try {
                cr.query(MediaStore.Files.getContentUri("external"), arrayOf(MediaStore.MediaColumns.DISPLAY_NAME, MediaStore.MediaColumns.SIZE), null, null, null)?.use { c ->
                    while (c.moveToNext()) have += "${c.getString(0)}|${c.getLong(1)}"
                }
            } catch (_: Exception) {}
        }
        var sent = 0; var same = 0; var failed = 0; var total = 0L; var last = ""
        for ((i, it) in items.withIndex()) {
            kotlinx.coroutines.currentCoroutineContext().ensureActive()
            val name = it.s("name"); val size = it.l("size")
            if ("$name|$size" in have) { same++; continue }
            say("${label(kind)}: ${i + 1} of ${items.size}, $name")
            val (coll, folder) = target(kind, it.s("path"), name)
            try {
                withContext(Dispatchers.IO) {
                    if (all && kind == "docs") {
                        // with all files access a document goes straight into the folder
                        val d = File(android.os.Environment.getExternalStorageDirectory(), folder).apply { mkdirs() }
                        var f = File(d, name)
                        if (f.exists()) f = File(d, name.substringBeforeLast('.') + " (restored)" + (if ('.' in name) "." + name.substringAfterLast('.') else ""))
                        try { f.outputStream().use { o -> download("$dst/${it.s("path")}", o) } } catch (e: Exception) { f.delete(); throw e }
                        android.media.MediaScannerConnection.scanFile(ctx, arrayOf(f.path), null, null)
                    } else {
                        val v = ContentValues().apply {
                            put(MediaStore.MediaColumns.DISPLAY_NAME, name)
                            put(MediaStore.MediaColumns.MIME_TYPE, mime(name))
                            put(MediaStore.MediaColumns.RELATIVE_PATH, "$folder/")
                            put(MediaStore.MediaColumns.IS_PENDING, 1)
                        }
                        val u = cr.insert(coll, v) ?: throw Exception("Android did not accept $name in $folder")
                        try {
                            cr.openOutputStream(u)?.use { o -> download("$dst/${it.s("path")}", o) } ?: throw Exception("cannot write $name")
                            cr.update(u, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
                        } catch (e: Exception) { try { cr.delete(u, null, null) } catch (_: Exception) {}; throw e }
                    }
                }
                have += "$name|$size"; sent++; total += size
            } catch (e: kotlinx.coroutines.CancellationException) { throw e }
            catch (e: Exception) { failed++; last = e.message ?: ""; if (failed >= 10 && sent == 0) break }
        }
        return listOfNotNull(if (sent > 0) "$sent ${label(kind).lowercase()} restored (${bytes(total)})" else null,
            if (same > 0) "$same already on the phone" else null,
            if (failed > 0) "$failed failed: $last" else null).joinToString(", ").ifEmpty { "${label(kind).lowercase()}: nothing to restore" }
    }
}

/** The package installer's answers for apps being restored: its confirmation screen, or the outcome. */
class RestoreInstallReceiver : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        val id = i.getIntExtra("sid", -1)
        val st = i.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
        if (st == PackageInstaller.STATUS_PENDING_USER_ACTION) {
            @Suppress("DEPRECATION") val confirm = if (Build.VERSION.SDK_INT >= 33) i.getParcelableExtra(Intent.EXTRA_INTENT, Intent::class.java) else i.getParcelableExtra(Intent.EXTRA_INTENT)
            confirm?.let { try { c.startActivity(it.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) } catch (_: Exception) { PhoneRestore.installs[id]?.complete(false to "Android did not show the installer") } }
            return
        }
        PhoneRestore.installs[id]?.complete((st == PackageInstaller.STATUS_SUCCESS) to (i.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE) ?: ""))
    }
}

/**
 * While Action Tunnel is the messaging app for a restore, Android hands it the texts that arrive:
 * they are saved in the inbox like any other, and a notification says to switch back.
 */
class SmsDeliverReceiver : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        if (i.action != Telephony.Sms.Intents.SMS_DELIVER_ACTION) return
        val parts = try { Telephony.Sms.Intents.getMessagesFromIntent(i) } catch (_: Exception) { null } ?: return
        if (parts.isEmpty()) return
        val from = parts[0].displayOriginatingAddress ?: ""
        val body = parts.joinToString("") { it.displayMessageBody ?: "" }
        try {
            c.contentResolver.insert(Telephony.Sms.Inbox.CONTENT_URI, ContentValues().apply {
                put("address", from); put("body", body); put("date", System.currentTimeMillis()); put("date_sent", parts[0].timestampMillis)
                put("read", 0); put("seen", 0); put("type", Telephony.Sms.MESSAGE_TYPE_INBOX)
                i.extras?.getInt("subscription", -1)?.takeIf { it >= 0 }?.let { put("sub_id", it) }
            })
        } catch (_: Exception) {}
        try {
            val open = PendingIntent.getActivity(c, 7410, Intent(Settings.ACTION_MANAGE_DEFAULT_APPS_SETTINGS), PendingIntent.FLAG_IMMUTABLE)
            val n = NotificationCompat.Builder(c, "alerts").setSmallIcon(R.drawable.ic_stat).setContentTitle("Text from $from")
                .setContentText("Saved. Choose your usual messaging app again to read and answer it.").setStyle(NotificationCompat.BigTextStyle().bigText("$body\n\nSaved. Choose your usual messaging app again (tap here) to read and answer it."))
                .setContentIntent(open).setAutoCancel(true).build()
            (c.getSystemService(Context.NOTIFICATION_SERVICE) as android.app.NotificationManager).notify(("sms" + from).hashCode(), n)
        } catch (_: Exception) {}
    }
}

/** Required of a messaging app; picture messages that arrive during a restore are left to the usual app once it is back. */
class MmsPushReceiver : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {}
}

/** Required of a messaging app ("reply with a text" to a call): Action Tunnel does not send texts. */
class SmsRespondService : Service() {
    override fun onBind(i: Intent?): IBinder? = null
    override fun onStartCommand(i: Intent?, flags: Int, startId: Int): Int { stopSelf(startId); return START_NOT_STICKY }
}

/** Required of a messaging app: someone tried to write a text while Action Tunnel was it. Points to switching back. */
class SmsComposeActivity : android.app.Activity() {
    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        android.widget.Toast.makeText(this, "Action Tunnel is only the messaging app while it restores texts. Choose your usual messaging app again.", android.widget.Toast.LENGTH_LONG).show()
        try { startActivity(Intent(Settings.ACTION_MANAGE_DEFAULT_APPS_SETTINGS)) } catch (_: Exception) {}
        finish()
    }
}

/** 0.9.4: "Restore to this phone" from a backup: what to put back, then it runs with progress on the screen. */
@Composable
fun RestoreDialog(dst: String, title: String, onDone: () -> Unit) {
    val ctx = AppState.ctx
    var kinds by remember { mutableStateOf(setOf<String>()) }
    var apps by remember { mutableStateOf<List<Triple<String, String, List<String>>>?>(null) }
    var pickApps by remember { mutableStateOf<Set<String>?>(null) }
    var showApps by remember { mutableStateOf(false) }
    LaunchedEffect("apps" in kinds) {
        if ("apps" in kinds && apps == null) apps = try { PhoneRestore.missingApps(ctx, dst) } catch (_: Exception) { emptyList() }
    }
    AppDialog(onDone, title = { Text("Restore to this phone") },
        text = {
            Column(Modifier.heightIn(max = 520.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (PhoneRestore.running) {
                    Text(PhoneRestore.progress.ifEmpty { "Restoring…" }, fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                    Text("You can leave this screen; the restore goes on. Android may ask you a few things along the way.", color = muted(), fontSize = 12.sp)
                    return@Column
                }
                if (PhoneRestore.result.isNotEmpty()) Banner(PhoneRestore.result)
                Text("Puts things from the backup of $title on this phone. Nothing on the phone is replaced or removed: what is already there is skipped.", fontSize = 13.sp)
                PhoneRestore.KINDS.forEach { k ->
                    CheckRow(PhoneRestore.label(k), k in kinds) { kinds = if (k in kinds) kinds - k else kinds + k }
                    if (k in kinds) Column(Modifier.padding(start = 48.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(PhoneRestore.note(k), color = muted(), fontSize = 12.sp)
                        if (k == "apps") {
                            val l = apps
                            when {
                                l == null -> Text("Looking for apps that are not on this phone…", color = muted(), fontSize = 12.sp)
                                l.isEmpty() -> Text("Every app in the backup is already on this phone.", color = muted(), fontSize = 12.sp)
                                else -> {
                                    val sel = pickApps ?: l.map { it.first }.toSet()
                                    Row { Text("${sel.size} of ${l.size} apps not on this phone", fontSize = 12.sp, modifier = Modifier.weight(1f).padding(top = 12.dp))
                                        TextButton({ showApps = !showApps }) { Text(if (showApps) "Hide" else "Choose", fontSize = 12.sp) } }
                                    if (showApps) l.forEach { a -> CheckRow(a.second, a.first in sel) { pickApps = if (a.first in sel) sel - a.first else sel + a.first } }
                                }
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            if (!PhoneRestore.running) TextButton({
                val k = kinds; val only = pickApps
                AppState.scope.launchSafe { PhoneRestore.run(ctx, dst, k, only) }
            }, enabled = kinds.isNotEmpty()) { Text("Restore") }
        },
        dismissButton = { TextButton(onDone) { Text("Close") } })
}
