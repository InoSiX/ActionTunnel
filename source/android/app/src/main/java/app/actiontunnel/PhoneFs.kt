package app.actiontunnel

import android.content.Context
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.MediaType
import okhttp3.RequestBody
import okio.BufferedSink
import okio.source
import org.json.JSONArray
import org.json.JSONObject

/**
 * Lets the account's other devices browse this phone's files (0.7.4, open question 25): the
 * site hands requests over in /api/phone/want, the phone answers to the device that asked.
 * Off until the owner turns it on (Settings › This phone). What can be seen: the folders picked
 * in Files › This phone, and the whole storage when all-files access is on. Read only.
 */
object PhoneFs {
    var allowed: Boolean
        get() = Store.bool("phoneBrowse")
        set(v) = Store.putBool("phoneBrowse", v)
    private val seen = LinkedHashSet<String>()

    fun onWant(ctx: Context, want: JSONObject, conn: SiteConn?) {
        val reqs = want.optJSONArray("fs")?.objs() ?: return
        val c = conn ?: return
        reqs.forEach { q ->
            synchronized(seen) { if (!seen.add(q.s("id"))) return@forEach; while (seen.size > 200) seen.remove(seen.first()) }
            CoroutineScope(Dispatchers.IO).launch { try { handle(ctx, c, q) } catch (e: Exception) { answer(c, q, false, e.message ?: "failed") } }
        }
    }

    private suspend fun answer(c: SiteConn, q: JSONObject, ok: Boolean, err: String = "", extra: JSONObject? = null) {
        val b = extra ?: JSONObject()
        b.put("ok", ok); if (err.isNotEmpty()) b.put("error", err)
        try { c.call("POST", "/api/phonefs/answer?id=${enc(q.s("id"))}", b, q.s("node")) } catch (_: Exception) {}
    }

    private fun roots(ctx: Context): JSONArray {
        val a = JSONArray()
        if (PhoneFolders.allAccess(ctx)) a.put(jobj("key" to PhoneFolders.ALL, "name" to "Phone storage"))
        PhoneFolders.list().forEachIndexed { i, (n, _) -> a.put(jobj("key" to "$i", "name" to n)) }
        return a
    }

    private suspend fun handle(ctx: Context, c: SiteConn, q: JSONObject) {
        if (!allowed) { answer(c, q, false, "Browsing this phone is off. On the phone: Action Tunnel › Settings › This phone › Let my devices browse this phone's files."); return }
        val path = q.s("path").trim('/')
        if (q.s("op") == "list" && path.isEmpty()) { answer(c, q, true, extra = jobj("roots" to roots(ctx), "entries" to JSONArray())); return }
        if (path.split('/').any { it == ".." }) { answer(c, q, false, "bad path"); return }
        val doc = PhoneFolders.resolve(ctx, "$PHONE_KEY/$path") ?: run { answer(c, q, false, "Not found on the phone (or the folder is no longer shared)."); return }
        when (q.s("op")) {
            "list" -> {
                if (!doc.isDirectory) { answer(c, q, false, "Not a folder"); return }
                val ents = JSONArray()
                doc.listFiles().sortedWith(compareBy({ !it.isDirectory }, { (it.name ?: "").lowercase() })).take(5000).forEach { f ->
                    ents.put(jobj("name" to (f.name ?: ""), "dir" to f.isDirectory, "size" to f.length(), "mod" to f.lastModified() / 1000))
                }
                answer(c, q, true, extra = jobj("entries" to ents))
            }
            "read" -> {
                if (doc.isDirectory) { answer(c, q, false, "That is a folder"); return }
                val size = doc.length(); val name = doc.name ?: "file"
                val body = object : RequestBody() {
                    override fun contentType(): MediaType = "application/octet-stream".toMediaType()
                    override fun contentLength() = size
                    override fun writeTo(sink: BufferedSink) { ctx.contentResolver.openInputStream(doc.uri)!!.source().use { sink.writeAll(it) } }
                }
                c.rawPut("/api/phonefs/data?id=${enc(q.s("id"))}&name=${enc(name)}&size=$size&node=${enc(q.s("node"))}", body).use { }
            }
            else -> answer(c, q, false, "unknown request")
        }
    }
}
