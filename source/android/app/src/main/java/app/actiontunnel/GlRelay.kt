package app.actiontunnel

import android.graphics.SurfaceTexture
import android.opengl.EGL14
import android.opengl.EGLConfig
import android.opengl.EGLContext
import android.opengl.EGLDisplay
import android.opengl.EGLExt
import android.opengl.EGLSurface
import android.opengl.GLES11Ext
import android.opengl.GLES20
import android.os.Handler
import android.os.HandlerThread
import android.os.SystemClock
import android.view.Surface
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.nio.FloatBuffer

/**
 * after 1.0.4: the repeats done by the app itself. Some encoders (Qualcomm on the S26) repeat
 * the last picture once or not at all when KEY_REPEAT_PREVIOUS_FRAME_AFTER is set. Here the
 * virtual display draws into a texture (still on the GPU, no copy to the processor) and this
 * thread draws that texture into the encoder's surface, at most [cap] times a second: a new
 * screen picture goes out at once, is repeated [BURST] times, two frames apart, so that it sharpens, and after
 * that [floor] times a second while the screen stays still.
 */
class GlRelay(@Volatile var cap: Int, @Volatile var floor: Int) {
    private val ht = HandlerThread("screendup-gl").also { it.start() }
    private val h = Handler(ht.looper)
    private var dpy: EGLDisplay = EGL14.EGL_NO_DISPLAY
    private var ctx: EGLContext = EGL14.EGL_NO_CONTEXT
    private var cfg: EGLConfig? = null
    private var pbuf: EGLSurface = EGL14.EGL_NO_SURFACE
    private var out: EGLSurface = EGL14.EGL_NO_SURFACE
    private var tex = 0
    private var prog = 0
    private var st: SurfaceTexture? = null
    /** Give this to the virtual display. */
    lateinit var input: Surface; private set
    private var w = 0; private var hgt = 0
    private var out2: EGLSurface = EGL14.EGL_NO_SURFACE // a second encoder's surface (ScreenDup.twin)
    private var w2 = 0; private var h2 = 0
    private val mtx = FloatArray(16)
    private var fresh = false
    private var have = false
    private var lastDraw = 0L
    private var left = 0 // repeats still owed to the last new picture
    @Volatile private var running = true
    @Volatile var drawn = 0L; private set
    @Volatile var repeated = 0L; private set

    /** Sets up EGL on its own thread; false when the GPU would not. */
    fun start(width: Int, height: Int): Boolean {
        var ok = false
        val done = java.util.concurrent.CountDownLatch(1)
        h.post {
            try { setup(width, height); ok = true } catch (e: Exception) { VLog.w("screendup: GL relay failed: $e") }
            done.countDown()
        }
        done.await()
        if (ok) h.post(tick)
        return ok
    }

    /** The encoder's new input surface (start, rotation): later frames go there, at this size. */
    fun target(s: Surface, width: Int, height: Int) {
        val done = java.util.concurrent.CountDownLatch(1)
        h.post {
            try {
                if (out != EGL14.EGL_NO_SURFACE) { EGL14.eglMakeCurrent(dpy, pbuf, pbuf, ctx); EGL14.eglDestroySurface(dpy, out) }
                out = EGL14.eglCreateWindowSurface(dpy, cfg, s, intArrayOf(EGL14.EGL_NONE), 0)
                w = width; hgt = height
                st?.setDefaultBufferSize(width, height)
                fresh = have // draw the last picture into the new encoder at once
                left = if (have) BURST else 0
            } catch (e: Exception) { VLog.w("screendup: GL target failed: $e"); out = EGL14.EGL_NO_SURFACE }
            done.countDown()
        }
        done.await()
    }

    /** A second encoder that gets every picture too, at its own size; null takes it away. */
    fun second(s: Surface?, width: Int, height: Int) {
        val done = java.util.concurrent.CountDownLatch(1)
        h.post {
            try {
                if (out2 != EGL14.EGL_NO_SURFACE) { EGL14.eglMakeCurrent(dpy, pbuf, pbuf, ctx); EGL14.eglDestroySurface(dpy, out2); out2 = EGL14.EGL_NO_SURFACE }
                if (s != null) {
                    out2 = EGL14.eglCreateWindowSurface(dpy, cfg, s, intArrayOf(EGL14.EGL_NONE), 0)
                    w2 = width; h2 = height
                    fresh = have
                    left = if (have) BURST else 0
                }
            } catch (e: Exception) { VLog.w("screendup: GL second target failed: $e"); out2 = EGL14.EGL_NO_SURFACE }
            done.countDown()
        }
        done.await()
    }

    /** Draw the last picture once more soon (a key frame was asked for). */
    fun nudge() { h.post { if (left < 1) left = 1 } }

    fun release() {
        running = false
        h.post {
            try {
                EGL14.eglMakeCurrent(dpy, EGL14.EGL_NO_SURFACE, EGL14.EGL_NO_SURFACE, EGL14.EGL_NO_CONTEXT)
                if (out != EGL14.EGL_NO_SURFACE) EGL14.eglDestroySurface(dpy, out)
                if (out2 != EGL14.EGL_NO_SURFACE) EGL14.eglDestroySurface(dpy, out2)
                if (pbuf != EGL14.EGL_NO_SURFACE) EGL14.eglDestroySurface(dpy, pbuf)
                st?.release(); input.release()
                EGL14.eglDestroyContext(dpy, ctx); EGL14.eglTerminate(dpy)
            } catch (_: Exception) {}
            ht.quitSafely()
        }
    }

    private fun setup(width: Int, height: Int) {
        dpy = EGL14.eglGetDisplay(EGL14.EGL_DEFAULT_DISPLAY)
        val v = IntArray(2); check(EGL14.eglInitialize(dpy, v, 0, v, 1)) { "eglInitialize" }
        val attrs = intArrayOf(EGL14.EGL_RED_SIZE, 8, EGL14.EGL_GREEN_SIZE, 8, EGL14.EGL_BLUE_SIZE, 8,
            EGL14.EGL_RENDERABLE_TYPE, EGL14.EGL_OPENGL_ES2_BIT, EGL_RECORDABLE_ANDROID, 1,
            EGL14.EGL_SURFACE_TYPE, EGL14.EGL_WINDOW_BIT or EGL14.EGL_PBUFFER_BIT, EGL14.EGL_NONE)
        val cs = arrayOfNulls<EGLConfig>(1); val n = IntArray(1)
        check(EGL14.eglChooseConfig(dpy, attrs, 0, cs, 0, 1, n, 0) && n[0] > 0) { "no recordable EGL config" }
        cfg = cs[0]
        ctx = EGL14.eglCreateContext(dpy, cfg, EGL14.EGL_NO_CONTEXT, intArrayOf(EGL14.EGL_CONTEXT_CLIENT_VERSION, 2, EGL14.EGL_NONE), 0)
        check(ctx != EGL14.EGL_NO_CONTEXT) { "eglCreateContext" }
        pbuf = EGL14.eglCreatePbufferSurface(dpy, cfg, intArrayOf(EGL14.EGL_WIDTH, 1, EGL14.EGL_HEIGHT, 1, EGL14.EGL_NONE), 0)
        EGL14.eglMakeCurrent(dpy, pbuf, pbuf, ctx)
        val t = IntArray(1); GLES20.glGenTextures(1, t, 0); tex = t[0]
        GLES20.glBindTexture(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, tex)
        GLES20.glTexParameteri(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, GLES20.GL_TEXTURE_MIN_FILTER, GLES20.GL_LINEAR)
        GLES20.glTexParameteri(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, GLES20.GL_TEXTURE_MAG_FILTER, GLES20.GL_LINEAR)
        GLES20.glTexParameteri(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, GLES20.GL_TEXTURE_WRAP_S, GLES20.GL_CLAMP_TO_EDGE)
        GLES20.glTexParameteri(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, GLES20.GL_TEXTURE_WRAP_T, GLES20.GL_CLAMP_TO_EDGE)
        prog = program()
        w = width; hgt = height
        st = SurfaceTexture(tex).apply {
            setDefaultBufferSize(width, height)
            setOnFrameAvailableListener({ onFrame() }, h)
        }
        input = Surface(st)
    }

    private fun onFrame() {
        if (!running) return
        try { EGL14.eglMakeCurrent(dpy, pbuf, pbuf, ctx); st?.updateTexImage(); st?.getTransformMatrix(mtx) } catch (_: Exception) { return }
        have = true; fresh = true; left = BURST
        if (SystemClock.uptimeMillis() - lastDraw >= gap()) draw(false) // else the tick sends it, keeping the cap
    }

    // three quarters of a frame: a screen picture a millisecond early must not wait a whole tick
    private fun gap() = 750L / cap.coerceAtLeast(1)

    private val tick = object : Runnable {
        override fun run() {
            if (!running) return
            val now = SystemClock.uptimeMillis()
            val f = floor
            if (have && fresh && now - lastDraw >= gap()) draw(false)
            // repeats two frames apart: one right before the next screen picture would cost that picture
            else if (have && left > 0 && now - lastDraw >= 2000L / cap.coerceAtLeast(1)) { left--; draw(true) }
            else if (have && f > 0 && now - lastDraw >= 1000L / f) draw(true)
            h.postDelayed(this, (1000L / maxOf(cap, f, 1) / 2).coerceAtLeast(2))
        }
    }

    private fun draw(repeat: Boolean) {
        if (out == EGL14.EGL_NO_SURFACE) return
        if (out2 != EGL14.EGL_NO_SURFACE) paint(out2, w2, h2)
        if (!paint(out, w, hgt)) return
        lastDraw = SystemClock.uptimeMillis(); fresh = false
        drawn++; if (repeat) repeated++
    }

    private fun paint(to: EGLSurface, width: Int, height: Int): Boolean {
        try {
            EGL14.eglMakeCurrent(dpy, to, to, ctx)
            GLES20.glViewport(0, 0, width, height)
            GLES20.glUseProgram(prog)
            GLES20.glActiveTexture(GLES20.GL_TEXTURE0)
            GLES20.glBindTexture(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, tex)
            GLES20.glUniformMatrix4fv(uTex, 1, false, mtx, 0)
            GLES20.glEnableVertexAttribArray(aPos)
            GLES20.glVertexAttribPointer(aPos, 2, GLES20.GL_FLOAT, false, 0, quad)
            GLES20.glDrawArrays(GLES20.GL_TRIANGLE_STRIP, 0, 4)
            EGLExt.eglPresentationTimeANDROID(dpy, to, System.nanoTime())
            EGL14.eglSwapBuffers(dpy, to)
            return true
        } catch (_: Exception) { return false }
    }

    private var aPos = 0; private var uTex = 0
    private val quad: FloatBuffer = ByteBuffer.allocateDirect(32).order(ByteOrder.nativeOrder()).asFloatBuffer()
        .apply { put(floatArrayOf(-1f, -1f, 1f, -1f, -1f, 1f, 1f, 1f)); position(0) }

    private fun program(): Int {
        fun sh(type: Int, src: String) = GLES20.glCreateShader(type).also { GLES20.glShaderSource(it, src); GLES20.glCompileShader(it) }
        val vs = sh(GLES20.GL_VERTEX_SHADER, """
            attribute vec2 aPos; uniform mat4 uTex; varying vec2 vUv;
            void main() { gl_Position = vec4(aPos, 0.0, 1.0); vUv = (uTex * vec4(aPos * 0.5 + 0.5, 0.0, 1.0)).xy; }
        """.trimIndent())
        val fs = sh(GLES20.GL_FRAGMENT_SHADER, """
            #extension GL_OES_EGL_image_external : require
            precision mediump float; uniform samplerExternalOES sTex; varying vec2 vUv;
            void main() { gl_FragColor = texture2D(sTex, vUv); }
        """.trimIndent())
        val p = GLES20.glCreateProgram(); GLES20.glAttachShader(p, vs); GLES20.glAttachShader(p, fs); GLES20.glLinkProgram(p)
        val ok = IntArray(1); GLES20.glGetProgramiv(p, GLES20.GL_LINK_STATUS, ok, 0)
        check(ok[0] != 0) { "shader link: " + GLES20.glGetProgramInfoLog(p) }
        aPos = GLES20.glGetAttribLocation(p, "aPos"); uTex = GLES20.glGetUniformLocation(p, "uTex")
        return p
    }

    private companion object {
        const val EGL_RECORDABLE_ANDROID = 0x3142
        const val BURST = 24
    }
}
