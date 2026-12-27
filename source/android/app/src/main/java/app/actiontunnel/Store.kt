package app.actiontunnel

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import org.json.JSONArray
import org.json.JSONObject
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

// ---------- JSON helpers ----------

fun JSONObject.s(k: String, d: String = ""): String = if (has(k) && !isNull(k)) optString(k, d) else d
fun JSONObject.i(k: String, d: Int = 0): Int = optInt(k, d)
fun JSONObject.l(k: String, d: Long = 0): Long = optLong(k, d)
fun JSONObject.d(k: String, d: Double = 0.0): Double = optDouble(k, d).let { if (it.isNaN()) d else it }
fun JSONObject.b(k: String, d: Boolean = false): Boolean = optBoolean(k, d)
fun JSONObject.o(k: String): JSONObject = optJSONObject(k) ?: JSONObject()
fun JSONObject.a(k: String): JSONArray = optJSONArray(k) ?: JSONArray()
fun JSONArray.objs(): List<JSONObject> = (0 until length()).mapNotNull { optJSONObject(it) }
fun JSONArray.strs(): List<String> = (0 until length()).map { optString(it) }
fun JSONArray.nums(): List<Double> = (0 until length()).map { optDouble(it) }
fun jobj(vararg p: Pair<String, Any?>): JSONObject = JSONObject().apply { p.forEach { put(it.first, it.second ?: JSONObject.NULL) } }

// ---------- encrypted storage ----------

/** Everything sensitive (device secret, session token) is encrypted with an AES key held in the Android Keystore. */
object Vault {
    private const val ALIAS = "actiontunnel.vault"
    @Volatile private var cached: SecretKey? = null

    @Synchronized
    private fun key(): SecretKey {
        cached?.let { return it }
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(ALIAS, null) as? SecretKey)?.let { cached = it; return it }
        val g = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        val spec = KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setKeySize(256)
        try { spec.setIsStrongBoxBacked(true); g.init(spec.build()); return g.generateKey().also { cached = it } } catch (_: Exception) {}
        spec.setIsStrongBoxBacked(false)
        g.init(spec.build())
        return g.generateKey().also { cached = it }
    }

    fun seal(plain: String): String {
        val c = Cipher.getInstance("AES/GCM/NoPadding")
        c.init(Cipher.ENCRYPT_MODE, key())
        val out = c.iv + c.doFinal(plain.toByteArray())
        return Base64.encodeToString(out, Base64.NO_WRAP)
    }

    fun openStrict(sealed: String): String {
        val b = Base64.decode(sealed, Base64.NO_WRAP)
        val c = Cipher.getInstance("AES/GCM/NoPadding")
        c.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, b, 0, 12))
        return String(c.doFinal(b, 12, b.size - 12))
    }

    fun open(sealed: String): String? = try { openStrict(sealed) } catch (_: Exception) { null }
}

data class NodeEntry(
    val id: String, val name: String, val kind: String, val addrs: List<String>, val pub: List<String>,
    val fp: String, val mac: String, val broadcast: String, val relay: Boolean,
    /** every physical adapter remembered for Wake-on-LAN (mac to broadcast), wired first */
    val macs: List<Pair<String, String>> = emptyList(),
    /** certificate staged on the device, valid after its next restart */
    val nextFp: String = ""
) {
    fun toJson() = jobj("id" to id, "name" to name, "kind" to kind, "addrs" to JSONArray(addrs), "pub" to JSONArray(pub),
        "fp" to fp, "mac" to mac, "broadcast" to broadcast, "relay" to relay,
        "wakeMacs" to JSONArray(macs.map { jobj("mac" to it.first, "broadcast" to it.second) }), "nextFp" to nextFp)

    companion object {
        fun from(o: JSONObject) = NodeEntry(o.s("id"), o.s("name"), o.s("kind"), o.a("addrs").strs(), o.a("pub").strs(),
            o.s("fp"), o.s("mac"), o.s("broadcast"), o.b("relay"), o.a("wakeMacs").objs().map { it.s("mac") to it.s("broadcast") }, o.s("nextFp"))
    }
}

data class SiteEntry(
    val id: String, var name: String, var nodes: List<NodeEntry>, val deviceId: String, val deviceSecret: String,
    var user: String = "", var token: String = "", var lastAddr: String = "", var lastNode: String = "",
    /** the account key, so the phone can sign in on any device of the site (encrypted like the rest) */
    var keySeed: String = "",
    /** with a sign-in QR code (0.8.3): keySeed is the delegated key, and this its certificate */
    var keyCert: String = "",
    /** 0.8.5: when a sign-in from a QR code ends (unix seconds; 0 = no end of its own) */
    var keyUntil: Long = 0
) {
    fun toJson() = jobj("id" to id, "name" to name, "nodes" to JSONArray(nodes.map { it.toJson() }), "deviceId" to deviceId,
        "deviceSecret" to deviceSecret, "user" to user, "token" to token, "lastAddr" to lastAddr, "lastNode" to lastNode, "keySeed" to keySeed, "keyCert" to keyCert, "keyUntil" to keyUntil)

    companion object {
        fun from(o: JSONObject) = SiteEntry(o.s("id"), o.s("name"), o.a("nodes").objs().map { NodeEntry.from(it) }, o.s("deviceId"),
            o.s("deviceSecret"), o.s("user"), o.s("token"), o.s("lastAddr"), o.s("lastNode"), o.s("keySeed"), o.s("keyCert"), o.l("keyUntil"))
    }
}

/** Sites this phone is paired with (one phone can manage several sites) and user preferences. */
object Store {
    private lateinit var ctx: Context
    private val prefs by lazy { ctx.getSharedPreferences("at", Context.MODE_PRIVATE) }
    // after 1.0.3: one immutable list, replaced whole under a lock. Before, the connection code,
    // the UI and the node-list refresh changed one shared MutableList at once while another
    // thread iterated or saved it: the app crashed when SiX-NAS restarted (seen on an S23 Ultra),
    // and a save between upsert's remove and add could have written the list without the site.
    @Volatile var sites: List<SiteEntry> = emptyList()
        private set
    private val lock = Any()
    @Volatile var loadError: String? = null
        private set
    @Volatile private var locked = false

    fun init(c: Context) {
        ctx = c.applicationContext
        reload()
    }

    // the media players' volume and mute, remembered on this phone
    fun volume(): Float = prefs.getFloat("vol", 1f).coerceIn(0f, 1f)
    fun volumeMuted(): Boolean = prefs.getBoolean("volMuted", false)
    fun saveVolume(v: Float, muted: Boolean) {
        prefs.edit().apply { if (v > 0f) putFloat("vol", v); putBoolean("volMuted", muted) }.apply()
    }

    fun reload(): Boolean = synchronized(lock) {
        val sealed = prefs.getString("sites", null)
        if (sealed == null) {
            sites = emptyList(); locked = false; loadError = null
            return true
        }
        try {
            val txt = Vault.openStrict(sealed)
            sites = JSONArray(txt).objs().map { SiteEntry.from(it) }
            locked = false; loadError = null
            true
        } catch (e: Exception) {
            android.util.Log.e("ActionTunnel", "failed to unlock saved clusters from Android Keystore", e)
            sites = emptyList(); locked = true
            loadError = "Could not unlock saved clusters from Android Keystore (${e.message ?: e.javaClass.simpleName}). Your saved data was kept: tap Retry, or Start over to pair again."
            false
        }
    }

    /** Gives up on saved clusters that cannot be unlocked (e.g. restored onto another phone): pair again. */
    fun discardLocked() = synchronized(lock) {
        prefs.edit().remove("sites").apply()
        sites = emptyList(); locked = false; loadError = null
    }

    fun save() = synchronized(lock) {
        if (locked) {
            android.util.Log.w("ActionTunnel", "refusing to overwrite saved clusters while Keystore is locked")
            return
        }
        prefs.edit().putString("sites", Vault.seal(JSONArray(sites.map { it.toJson() }).toString())).apply()
    }

    fun upsert(s: SiteEntry) = synchronized(lock) {
        sites = sites.filter { it.id != s.id } + s
        save()
    }

    fun remove(id: String) = synchronized(lock) {
        sites = sites.filter { it.id != id }
        save()
        if (current == id) current = sites.firstOrNull()?.id ?: ""
    }

    var current: String
        get() = prefs.getString("current", "") ?: ""
        set(v) = prefs.edit().putString("current", v).apply()

    fun site(): SiteEntry? = sites.find { it.id == current } ?: sites.firstOrNull()

    fun str(k: String, d: String = "") = prefs.getString(k, d) ?: d
    fun putStr(k: String, v: String) = prefs.edit().putString(k, v).apply()
    fun bool(k: String, d: Boolean = false) = prefs.getBoolean(k, d)
    fun putBool(k: String, v: Boolean) = prefs.edit().putBoolean(k, v).apply()
    fun long(k: String, d: Long = 0) = prefs.getLong(k, d)
    fun putLong(k: String, v: Long) = prefs.edit().putLong(k, v).apply()
}
