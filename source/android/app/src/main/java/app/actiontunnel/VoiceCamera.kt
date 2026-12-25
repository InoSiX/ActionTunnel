package app.actiontunnel

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.SurfaceTexture
import android.hardware.camera2.CameraCaptureSession
import android.hardware.camera2.CameraCharacteristics
import android.hardware.camera2.CameraDevice
import android.hardware.camera2.CameraManager
import android.hardware.camera2.CaptureRequest
import android.hardware.camera2.params.OutputConfiguration
import android.hardware.camera2.params.SessionConfiguration
import android.hardware.display.DisplayManager
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaFormat
import android.opengl.EGL14
import android.opengl.EGLConfig
import android.opengl.EGLExt
import android.opengl.EGLSurface
import android.opengl.GLES11Ext
import android.opengl.GLES20
import android.opengl.Matrix
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.HandlerThread
import android.os.Looper
import android.util.Range
import android.util.Size
import android.view.Display
import android.view.OrientationEventListener
import android.view.Surface
import android.view.TextureView
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.launch
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.concurrent.Executor

/**
 * Shares this phone's camera into the active voice channel. It goes out as a shared screen does
 * (H.264 Annex B as `[0x10][flags][data]`), marked `cam` so viewers call it a webcam.
 *
 * Camera2 draws into a texture, which is drawn with OpenGL into the hardware encoder, turned by
 * how the phone is held: upright in portrait, wide in landscape. It stops when the app leaves
 * the screen (Android takes the camera away from an app in the background).
 */
object VoiceCamera {
    private const val CODEC_NAME = "avc1.42E032"
    private const val FPS = 30
    private const val MAX_PACKET_BYTES = 1_000_000

    var active by mutableStateOf(false)
        private set
    var front by mutableStateOf(true)
        private set
    var err by mutableStateOf("")

    private val main = Handler(Looper.getMainLooper())
    @Volatile private var run: Run? = null

    /** The Camera button: stop, or ask for the camera and start. */
    fun toggle(ctx: Context) {
        if (run != null) { stop(); return }
        if (!NativeVoice.connected) { err = "Connect to voice before sharing your camera."; return }
        err = ""
        AppState.scope.launch {
            val ok = Act.perms?.invoke(arrayOf(android.Manifest.permission.CAMERA)) ?: false
            if (!ok) { err = "Allow the camera for Action Tunnel to share it."; return@launch }
            start(ctx.applicationContext)
        }
    }

    private fun start(ctx: Context) {
        if (run != null || !NativeVoice.connected) return
        VoiceScreenShare.stop() // one picture per person
        val r = Run(ctx)
        run = r
        active = true
        r.handler.post { r.open() }
    }

    /** Front <-> back. */
    fun flip() {
        val r = run ?: return
        front = !front
        r.handler.post { r.reopen() }
    }

    fun requestKeyFrame() { run?.keyFrame() }

    /** The on-screen picture of what others see (null: it went away). */
    fun preview(view: TextureView?, st: SurfaceTexture?, w: Int, h: Int) {
        val r = run ?: return
        r.handler.post { r.setPreview(st, w, h) }
    }

    fun stop(why: String = "") {
        val r = synchronized(this) { val x = run ?: return; run = null; x }
        r.handler.post { r.close() }
        if (r.announced && NativeVoice.connected) NativeVoice.send(jobj("t" to "share", "name" to ""))
        main.post { active = false; if (why.isNotEmpty()) err = why }
        VLog.i("voice camera stopped $why")
    }

    /** One sharing of the camera; everything but [stop] and [keyFrame] happens on its own thread. */
    private class Run(private val ctx: Context) {
        private val thread = HandlerThread("voice-camera").also { it.start() }
        val handler = Handler(thread.looper)
        @Volatile var announced = false

        private var closed = false
        private var device: CameraDevice? = null
        private var session: CameraCaptureSession? = null
        private var opening = 0

        private var egl = EGL14.EGL_NO_DISPLAY
        private var eglCtx = EGL14.EGL_NO_CONTEXT
        private var eglCfg: EGLConfig? = null
        private var pbuffer: EGLSurface = EGL14.EGL_NO_SURFACE
        private var prog = 0
        private var texId = 0
        private var tex: SurfaceTexture? = null
        private var camSurface: Surface? = null
        private var haveFrame = false

        @Volatile private var codec: MediaCodec? = null
        private var encSurface: Surface? = null
        private var encEgl: EGLSurface = EGL14.EGL_NO_SURFACE
        private var w = 0
        private var h = 0

        private var viewSurface: Surface? = null
        private var viewEgl: EGLSurface = EGL14.EGL_NO_SURFACE
        private var viewW = 0
        private var viewH = 0

        private var size = Size(1280, 720)
        private var sensor = 90
        private var isFront = true
        @Volatile private var turn = 0 // how the phone is held: 0, 90, 180, 270 clockwise
        private var turnListener: OrientationEventListener? = null
        private var lastKeyAsk = 0L
        private var lastKeyAt = 0L

        private val st = FloatArray(16)
        private val m = FloatArray(16)
        private val quad: java.nio.FloatBuffer = ByteBuffer.allocateDirect(64).order(ByteOrder.nativeOrder()).asFloatBuffer().apply {
            put(floatArrayOf(-1f, -1f, 0f, 0f, 1f, -1f, 1f, 0f, -1f, 1f, 0f, 1f, 1f, 1f, 1f, 1f)); position(0)
        }

        fun open() {
            try {
                setupGl()
                turnListener = object : OrientationEventListener(ctx) {
                    override fun onOrientationChanged(deg: Int) {
                        if (deg == ORIENTATION_UNKNOWN) return
                        // past halfway plus a margin, so a phone held near 45° does not flap
                        val d = Math.floorMod(deg - turn + 180, 360) - 180
                        if (Math.abs(d) > 55) turn = ((deg + 45) / 90 * 90) % 360
                    }
                }.also { if (it.canDetectOrientation()) it.enable() }
                openCamera()
            } catch (e: Exception) {
                fail("The camera cannot be used: ${e.message ?: e.javaClass.simpleName}")
            }
        }

        fun reopen() {
            if (closed) return
            closeCamera()
            haveFrame = false
            try { openCamera() } catch (e: Exception) { fail("The camera cannot be used: ${e.message ?: e.javaClass.simpleName}") }
        }

        private fun fail(why: String) {
            VLog.w("voice camera: $why")
            if (VoiceCamera.run === this) VoiceCamera.stop(why)
        }

        @SuppressLint("MissingPermission")
        private fun openCamera() {
            val cm = ctx.getSystemService(CameraManager::class.java) ?: throw IllegalStateException("no camera service")
            val want = if (VoiceCamera.front) CameraCharacteristics.LENS_FACING_FRONT else CameraCharacteristics.LENS_FACING_BACK
            val ids = cm.cameraIdList
            val id = ids.firstOrNull { cm.getCameraCharacteristics(it).get(CameraCharacteristics.LENS_FACING) == want }
                ?: ids.firstOrNull() ?: throw IllegalStateException("this phone has no camera")
            val ch = cm.getCameraCharacteristics(id)
            isFront = ch.get(CameraCharacteristics.LENS_FACING) == CameraCharacteristics.LENS_FACING_FRONT
            sensor = ch.get(CameraCharacteristics.SENSOR_ORIENTATION) ?: 90
            val sizes = ch.get(CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP)?.getOutputSizes(SurfaceTexture::class.java).orEmpty()
            size = sizes.filter { it.width <= 1280 && it.height <= 720 }
                .sortedWith(compareBy({ Math.abs(it.width * 9 - it.height * 16) > 16 }, { -it.width * it.height }))
                .firstOrNull() ?: sizes.minByOrNull { it.width * it.height } ?: throw IllegalStateException("the camera offers no picture size")
            val fps: Range<Int>? = ch.get(CameraCharacteristics.CONTROL_AE_AVAILABLE_TARGET_FPS_RANGES)
                ?.filter { it.upper <= FPS }?.maxWithOrNull(compareBy({ it.upper }, { it.lower }))
            tex!!.setDefaultBufferSize(size.width, size.height)
            val gen = ++opening
            cm.openCamera(id, object : CameraDevice.StateCallback() {
                override fun onOpened(d: CameraDevice) {
                    if (closed || gen != opening) { d.close(); return }
                    device = d
                    try { startSession(d, fps) } catch (e: Exception) { fail("The camera would not start: ${e.message ?: e.javaClass.simpleName}") }
                }
                override fun onDisconnected(d: CameraDevice) {
                    d.close()
                    if (gen == opening) fail("Camera stopped: another app took it, or Action Tunnel left the screen.")
                }
                override fun onError(d: CameraDevice, error: Int) {
                    d.close()
                    if (gen == opening) fail("Camera stopped (error $error). It also stops when Action Tunnel leaves the screen.")
                }
            }, handler)
        }

        private fun startSession(d: CameraDevice, fps: Range<Int>?) {
            val s = camSurface!!
            val out = OutputConfiguration(s)
            // others see the front camera as it is, not as a mirror
            if (Build.VERSION.SDK_INT >= 33) out.mirrorMode = OutputConfiguration.MIRROR_MODE_NONE
            d.createCaptureSession(SessionConfiguration(SessionConfiguration.SESSION_REGULAR, listOf(out), Executor { handler.post(it) },
                object : CameraCaptureSession.StateCallback() {
                    override fun onConfigured(cs: CameraCaptureSession) {
                        if (closed || device !== d) return
                        session = cs
                        try {
                            val req = d.createCaptureRequest(CameraDevice.TEMPLATE_RECORD)
                            req.addTarget(s)
                            if (fps != null) req.set(CaptureRequest.CONTROL_AE_TARGET_FPS_RANGE, fps)
                            cs.setRepeatingRequest(req.build(), null, handler)
                        } catch (e: Exception) { fail("The camera would not start: ${e.message ?: e.javaClass.simpleName}") }
                    }
                    override fun onConfigureFailed(cs: CameraCaptureSession) { fail("The camera would not start.") }
                }))
        }

        private fun closeCamera() {
            opening++
            try { session?.close() } catch (_: Exception) {}
            session = null
            try { device?.close() } catch (_: Exception) {}
            device = null
        }

        // ---------------- drawing ----------------

        private fun setupGl() {
            egl = EGL14.eglGetDisplay(EGL14.EGL_DEFAULT_DISPLAY)
            val v = IntArray(2)
            check(EGL14.eglInitialize(egl, v, 0, v, 1)) { "no EGL" }
            val cfgs = arrayOfNulls<EGLConfig>(1)
            val n = IntArray(1)
            val attrs = intArrayOf(
                EGL14.EGL_RED_SIZE, 8, EGL14.EGL_GREEN_SIZE, 8, EGL14.EGL_BLUE_SIZE, 8,
                EGL14.EGL_RENDERABLE_TYPE, EGL14.EGL_OPENGL_ES2_BIT,
                EGL14.EGL_SURFACE_TYPE, EGL14.EGL_WINDOW_BIT or EGL14.EGL_PBUFFER_BIT,
                0x3142 /* EGL_RECORDABLE_ANDROID */, 1, EGL14.EGL_NONE,
            )
            check(EGL14.eglChooseConfig(egl, attrs, 0, cfgs, 0, 1, n, 0) && n[0] > 0) { "no EGL config" }
            eglCfg = cfgs[0]
            eglCtx = EGL14.eglCreateContext(egl, eglCfg, EGL14.EGL_NO_CONTEXT, intArrayOf(EGL14.EGL_CONTEXT_CLIENT_VERSION, 2, EGL14.EGL_NONE), 0)
            pbuffer = EGL14.eglCreatePbufferSurface(egl, eglCfg, intArrayOf(EGL14.EGL_WIDTH, 1, EGL14.EGL_HEIGHT, 1, EGL14.EGL_NONE), 0)
            check(EGL14.eglMakeCurrent(egl, pbuffer, pbuffer, eglCtx)) { "EGL context would not start" }
            prog = GLES20.glCreateProgram()
            GLES20.glAttachShader(prog, shader(GLES20.GL_VERTEX_SHADER,
                "attribute vec4 p;attribute vec4 t;uniform mat4 m;varying vec2 v;void main(){gl_Position=p;v=(m*t).xy;}"))
            GLES20.glAttachShader(prog, shader(GLES20.GL_FRAGMENT_SHADER,
                "#extension GL_OES_EGL_image_external : require\nprecision mediump float;varying vec2 v;uniform samplerExternalOES s;void main(){gl_FragColor=texture2D(s,v);}"))
            GLES20.glLinkProgram(prog)
            val ids = IntArray(1)
            GLES20.glGenTextures(1, ids, 0)
            texId = ids[0]
            GLES20.glBindTexture(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, texId)
            GLES20.glTexParameteri(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, GLES20.GL_TEXTURE_MIN_FILTER, GLES20.GL_LINEAR)
            GLES20.glTexParameteri(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, GLES20.GL_TEXTURE_MAG_FILTER, GLES20.GL_LINEAR)
            GLES20.glTexParameteri(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, GLES20.GL_TEXTURE_WRAP_S, GLES20.GL_CLAMP_TO_EDGE)
            GLES20.glTexParameteri(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, GLES20.GL_TEXTURE_WRAP_T, GLES20.GL_CLAMP_TO_EDGE)
            val t = SurfaceTexture(texId)
            t.setOnFrameAvailableListener({ frame() }, handler)
            tex = t
            camSurface = Surface(t)
        }

        private fun shader(type: Int, src: String): Int {
            val s = GLES20.glCreateShader(type)
            GLES20.glShaderSource(s, src)
            GLES20.glCompileShader(s)
            val ok = IntArray(1)
            GLES20.glGetShaderiv(s, GLES20.GL_COMPILE_STATUS, ok, 0)
            check(ok[0] != 0) { GLES20.glGetShaderInfoLog(s) }
            return s
        }

        /** Draws the camera's picture, upright for a phone held at [held] degrees. */
        private fun draw(held: Int, mirror: Boolean) {
            val cw = if (isFront) (360 - held) % 360 else held
            System.arraycopy(st, 0, m, 0, 16)
            Matrix.translateM(m, 0, 0.5f, 0.5f, 0f)
            // before Android 13 the system hands the front camera over mirrored: turn it back
            if (isFront && Build.VERSION.SDK_INT < 33) Matrix.scaleM(m, 0, -1f, 1f, 1f)
            Matrix.rotateM(m, 0, cw.toFloat(), 0f, 0f, 1f)
            if (mirror) Matrix.scaleM(m, 0, -1f, 1f, 1f)
            Matrix.translateM(m, 0, -0.5f, -0.5f, 0f)
            GLES20.glUseProgram(prog)
            GLES20.glActiveTexture(GLES20.GL_TEXTURE0)
            GLES20.glBindTexture(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, texId)
            val p = GLES20.glGetAttribLocation(prog, "p")
            val t = GLES20.glGetAttribLocation(prog, "t")
            quad.position(0); GLES20.glVertexAttribPointer(p, 2, GLES20.GL_FLOAT, false, 16, quad); GLES20.glEnableVertexAttribArray(p)
            quad.position(2); GLES20.glVertexAttribPointer(t, 2, GLES20.GL_FLOAT, false, 16, quad); GLES20.glEnableVertexAttribArray(t)
            GLES20.glUniformMatrix4fv(GLES20.glGetUniformLocation(prog, "m"), 1, false, m, 0)
            GLES20.glDrawArrays(GLES20.GL_TRIANGLE_STRIP, 0, 4)
        }

        /** The picture's size with the phone held at [held] degrees. */
        private fun shape(held: Int): Pair<Int, Int> {
            var a = size.width; var b = size.height
            if (sensor % 180 != 0) a = b.also { b = a }
            if (held % 180 != 0) a = b.also { b = a }
            return a to b
        }

        private fun frame() {
            if (closed) return
            try {
                EGL14.eglMakeCurrent(egl, pbuffer, pbuffer, eglCtx)
                val t = tex ?: return
                t.updateTexImage()
                t.getTransformMatrix(st)
                if (device == null) return
                haveFrame = true
                val held = turn
                val (sw, sh) = shape(held)
                if (codec == null || (sw > sh) != (w > h)) openEncoder(sw, sh)
                EGL14.eglMakeCurrent(egl, encEgl, encEgl, eglCtx)
                GLES20.glViewport(0, 0, w, h)
                draw(held, false)
                EGLExt.eglPresentationTimeANDROID(egl, encEgl, t.timestamp)
                EGL14.eglSwapBuffers(egl, encEgl)
                drawPreview()
                val now = System.currentTimeMillis()
                // a key frame at least every 5 s, so someone who starts watching sees a picture soon
                if (now - lastKeyAt > 5_000L) keyFrame()
            } catch (e: Exception) {
                fail("The camera picture stopped: ${e.message ?: e.javaClass.simpleName}")
            }
        }

        // ---------------- the preview ----------------

        fun setPreview(st: SurfaceTexture?, pw: Int, ph: Int) {
            if (closed || egl == EGL14.EGL_NO_DISPLAY) return
            dropPreview()
            if (st == null) return
            try {
                val s = Surface(st)
                viewSurface = s
                viewEgl = EGL14.eglCreateWindowSurface(egl, eglCfg, s, intArrayOf(EGL14.EGL_NONE), 0)
                viewW = pw; viewH = ph
            } catch (e: Exception) { VLog.w("voice camera preview: $e"); dropPreview() }
        }

        private fun dropPreview() {
            if (viewEgl != EGL14.EGL_NO_SURFACE) { EGL14.eglMakeCurrent(egl, pbuffer, pbuffer, eglCtx); EGL14.eglDestroySurface(egl, viewEgl) }
            viewEgl = EGL14.EGL_NO_SURFACE
            viewSurface?.release()
            viewSurface = null
        }

        private fun drawPreview() {
            if (viewEgl == EGL14.EGL_NO_SURFACE || !haveFrame) return
            // upright on the screen as it is turned now (not by gravity), and mirrored for the front camera
            val rot = when (ctx.getSystemService(DisplayManager::class.java)?.getDisplay(Display.DEFAULT_DISPLAY)?.rotation) {
                Surface.ROTATION_90 -> 90
                Surface.ROTATION_180 -> 180
                Surface.ROTATION_270 -> 270
                else -> 0
            }
            val held = (360 - rot) % 360
            val (sw, sh) = shape(held)
            val k = minOf(viewW.toFloat() / sw, viewH.toFloat() / sh)
            val vw = (sw * k).toInt(); val vh = (sh * k).toInt()
            if (!EGL14.eglMakeCurrent(egl, viewEgl, viewEgl, eglCtx)) return
            GLES20.glViewport(0, 0, viewW, viewH)
            GLES20.glClearColor(0f, 0f, 0f, 1f)
            GLES20.glClear(GLES20.GL_COLOR_BUFFER_BIT)
            GLES20.glViewport((viewW - vw) / 2, (viewH - vh) / 2, vw, vh)
            draw(held, isFront)
            EGL14.eglSwapBuffers(egl, viewEgl)
        }

        // ---------------- encoder ----------------

        private fun openEncoder(sw: Int, sh: Int) {
            dropEncoder()
            val mime = MediaFormat.MIMETYPE_VIDEO_AVC
            var last: Exception? = null
            for (e in ScreenDup.encoders(mime)) {
                val vc = e.caps.videoCapabilities ?: continue
                val (cw, ch) = ScreenDup.fit(vc, sw, sh, 1280, FPS)
                if (cw <= 0) continue
                var c: MediaCodec? = null
                try {
                    c = MediaCodec.createByCodecName(e.name)
                    val f = MediaFormat.createVideoFormat(mime, cw, ch)
                    f.setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatSurface)
                    f.setInteger(MediaFormat.KEY_BIT_RATE, vc.bitrateRange.clamp(2_500_000))
                    f.setInteger(MediaFormat.KEY_FRAME_RATE, FPS)
                    f.setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 5)
                    f.setInteger(MediaFormat.KEY_PREPEND_HEADER_TO_SYNC_FRAMES, 1)
                    f.setInteger(MediaFormat.KEY_MAX_B_FRAMES, 0)
                    val profiles = e.caps.profileLevels.map { it.profile }
                    if (MediaCodecInfo.CodecProfileLevel.AVCProfileBaseline in profiles)
                        f.setInteger(MediaFormat.KEY_PROFILE, MediaCodecInfo.CodecProfileLevel.AVCProfileBaseline)
                    c.configure(f, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
                    val s = c.createInputSurface()
                    c.start()
                    encSurface = s
                    encEgl = EGL14.eglCreateWindowSurface(egl, eglCfg, s, intArrayOf(EGL14.EGL_NONE), 0)
                    w = cw; h = ch; codec = c
                    Thread({ drain(c, s) }, "voice-camera-enc").apply { isDaemon = true; start() }
                    if (!announced && VoiceCamera.run === this) {
                        announced = true
                        NativeVoice.shareUnwatched = false
                        NativeVoice.send(jobj("t" to "share", "name" to CODEC_NAME, "cam" to true))
                    }
                    VLog.i("voice camera: ${w}x$h, ${e.name}")
                    return
                } catch (x: Exception) {
                    last = x
                    try { c?.release() } catch (_: Exception) {}
                }
            }
            throw IllegalStateException("no video encoder (${last?.message ?: "?"})")
        }

        private fun dropEncoder() {
            EGL14.eglMakeCurrent(egl, pbuffer, pbuffer, eglCtx)
            if (encEgl != EGL14.EGL_NO_SURFACE) EGL14.eglDestroySurface(egl, encEgl)
            encEgl = EGL14.EGL_NO_SURFACE
            codec = null // its drain loop sees this and frees it
            encSurface = null
        }

        fun keyFrame() {
            val now = System.currentTimeMillis()
            if (now - lastKeyAsk < 300) return
            lastKeyAsk = now; lastKeyAt = now
            try { codec?.setParameters(Bundle().apply { putInt(MediaCodec.PARAMETER_KEY_REQUEST_SYNC_FRAME, 0) }) } catch (_: Exception) {}
        }

        private fun drain(c: MediaCodec, s: Surface) {
            val info = MediaCodec.BufferInfo()
            var csd: ByteArray? = null
            try {
                while (codec === c) {
                    val i = c.dequeueOutputBuffer(info, 20_000)
                    if (i < 0) continue
                    val buf = c.getOutputBuffer(i)
                    if (buf != null && info.size > 0) {
                        buf.position(info.offset); buf.limit(info.offset + info.size)
                        val b = ByteArray(info.size); buf.get(b)
                        if (info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG != 0) csd = b
                        else {
                            val key = info.flags and MediaCodec.BUFFER_FLAG_KEY_FRAME != 0
                            val cs = csd
                            send(if (key && cs != null && !ScreenDup.startsWithParams(b, "h264")) cs + b else b, key)
                        }
                    }
                    c.releaseOutputBuffer(i, false)
                }
            } catch (e: Exception) {
                if (codec === c) fail("The video encoder stopped: ${e.message ?: e.javaClass.simpleName}")
            } finally {
                try { c.stop() } catch (_: Exception) {}
                try { c.release() } catch (_: Exception) {}
                try { s.release() } catch (_: Exception) {}
            }
        }

        private fun send(data: ByteArray, key: Boolean) {
            if (VoiceCamera.run !== this || !NativeVoice.connected) return
            if (data.size + 2 > MAX_PACKET_BYTES) { keyFrame(); return }
            val pkt = ByteArray(data.size + 2)
            pkt[0] = 0x10
            pkt[1] = if (key) 1 else 0
            System.arraycopy(data, 0, pkt, 2, data.size)
            NativeVoice.sendVoice(pkt)
        }

        fun close() {
            if (closed) return
            closed = true
            try { turnListener?.disable() } catch (_: Exception) {}
            closeCamera()
            try {
                if (egl != EGL14.EGL_NO_DISPLAY) {
                    dropPreview()
                    dropEncoder()
                    camSurface?.release()
                    tex?.release()
                    EGL14.eglMakeCurrent(egl, EGL14.EGL_NO_SURFACE, EGL14.EGL_NO_SURFACE, EGL14.EGL_NO_CONTEXT)
                    EGL14.eglDestroySurface(egl, pbuffer)
                    EGL14.eglDestroyContext(egl, eglCtx)
                }
            } catch (e: Exception) { VLog.w("voice camera close: $e") }
            thread.quitSafely()
        }
    }
}
