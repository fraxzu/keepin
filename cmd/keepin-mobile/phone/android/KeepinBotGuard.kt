package dev.mygo

import android.content.Context
import android.os.Handler
import android.os.Looper
import android.webkit.CookieManager
import android.webkit.JavascriptInterface
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong
import org.json.JSONObject

/**
 * Cookie-less BotGuard VM & PO-token minter running in an offline Android WebView.
 *
 * All network calls (Waa/Create, Waa/GenerateIT) stay in Go. The WebView loads
 * an inline HTML harness with `blockNetworkLoads = true` and cookies disabled so
 * it only evaluates Google's BotGuard VM and mints PO tokens.
 */
internal object KeepinBotGuard {
    private const val BG_USER_AGENT =
        "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
    private const val CALL_TIMEOUT_MS = 15_000L

    private val main = Handler(Looper.getMainLooper())
    private val nextId = AtomicLong(1L)
    private val pending = ConcurrentHashMap<Long, PendingCall>()

    private var webView: WebView? = null
    private var loaded = false
    private var loading = false
    private var loads = 0L
    private var loadTimeout: Runnable? = null
    private var waitReady: ((String?) -> Unit)? = null

    private class PendingCall(val reply: PluginReply, val timeout: Runnable)

    fun snapshot(
        context: Context,
        interpreterJs: String,
        program: String,
        globalName: String,
        reply: PluginReply,
    ) {
        main.post {
            ensureLoaded(context.applicationContext, reload = loaded) { err ->
                if (err != null) {
                    reply.failure(PluginFailure("BotGuard", err))
                    return@ensureLoaded
                }
                val id = register(reply)
                val js = "window.__keepinSnapshot($id, ${JSONObject.quote(interpreterJs)}, ${JSONObject.quote(program)}, ${JSONObject.quote(globalName)});"
                webView?.evaluateJavascript(js, null)
            }
        }
    }

    fun mint(integrityToken: String, contentBinding: String, reply: PluginReply) {
        main.post {
            val wv = webView
            if (wv == null || !loaded) {
                reply.failure(PluginFailure("BotGuard", "BotGuard VM not initialized"))
                return@post
            }
            val id = register(reply)
            val js = "window.__keepinMint($id, ${JSONObject.quote(integrityToken)}, ${JSONObject.quote(contentBinding)});"
            wv.evaluateJavascript(js, null)
        }
    }

    private fun register(reply: PluginReply): Long {
        val id = nextId.getAndIncrement()
        val timeout = Runnable {
            pending.remove(id)?.let {
                it.reply.failure(PluginFailure("BotGuard", "BotGuard WebView timed out"))
            }
        }
        pending[id] = PendingCall(reply, timeout)
        main.postDelayed(timeout, CALL_TIMEOUT_MS)
        return id
    }

    private fun finish(id: Long, ok: Boolean, value: String) {
        val p = pending.remove(id) ?: return
        main.removeCallbacks(p.timeout)
        if (ok) {
            p.reply.success(value)
        } else {
            p.reply.failure(PluginFailure("BotGuard", value))
        }
    }

    private fun ensureLoaded(context: Context, reload: Boolean, onReady: (String?) -> Unit) {
        if (loaded && !reload && webView != null) {
            onReady(null)
            return
        }
        // The caller of an earlier snapshot has given up: Go asks one at a time.
        waitReady?.invoke("replaced by a newer snapshot")
        waitReady = onReady
        if (loading) return
        loading = true
        loaded = false
        val load = ++loads
        val timeout = Runnable { drop("BotGuard page did not load") }
        loadTimeout = timeout
        main.postDelayed(timeout, CALL_TIMEOUT_MS)
        try {
            val cm = CookieManager.getInstance()
            cm.setAcceptCookie(false)
            val wv = webView ?: WebView(context).also { created ->
                webView = created
                cm.setAcceptThirdPartyCookies(created, false)
                created.settings.apply {
                    javaScriptEnabled = true
                    domStorageEnabled = false
                    databaseEnabled = false
                    blockNetworkLoads = true
                    cacheMode = WebSettings.LOAD_NO_CACHE
                    userAgentString = BG_USER_AGENT
                }
                created.addJavascriptInterface(Bridge(), "KeepinBG")
                created.webViewClient = object : WebViewClient() {
                    // Without this, Android ends Keepin, downloads and all,
                    // when it ends the WebView's own process.
                    override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
                        if (view === webView) drop("BotGuard WebView ended")
                        return true
                    }
                }
            }
            val html = PO_TOKEN_HTML.replace("__LOAD__", load.toString())
            wv.loadDataWithBaseURL("https://www.youtube.com", html, "text/html", "utf-8", null)
        } catch (t: Throwable) {
            drop(t.toString())
        }
    }

    /** The page of that load has run its script; an earlier page's word is late. */
    private fun ready(load: Long) {
        if (load != loads || !loading) return
        loadTimeout?.let(main::removeCallbacks)
        loadTimeout = null
        loading = false
        loaded = true
        val waiting = waitReady
        waitReady = null
        waiting?.invoke(null)
    }

    /** Ends the WebView and all that waits for it. The next snapshot makes another. */
    private fun drop(why: String) {
        loadTimeout?.let(main::removeCallbacks)
        loadTimeout = null
        loading = false
        loaded = false
        val old = webView
        webView = null
        val waiting = waitReady
        waitReady = null
        waiting?.invoke(why)
        pending.keys.toList().forEach { finish(it, false, why) }
        old?.destroy()
    }

    private class Bridge {
        @JavascriptInterface
        fun onReady(load: Long) {
            main.post { ready(load) }
        }

        @JavascriptInterface
        fun onResult(id: Long, value: String) {
            finish(id, true, value)
        }

        @JavascriptInterface
        fun onError(id: Long, error: String) {
            finish(id, false, error)
        }
    }

    // Embedded inline because mygo plugins package Kotlin sources only (no plugin assets dir).
    private const val PO_TOKEN_HTML = """<!DOCTYPE html>
<html>
<head><meta charset="utf-8"></head>
<body>
<script>
(function () {
  function b64uToU8(s) {
    s = s.replace(/-/g, '+').replace(/_/g, '/');
    while (s.length % 4) s += '=';
    var bin = atob(s);
    var u8 = new Uint8Array(bin.length);
    for (var i = 0; i < bin.length; i++) u8[i] = bin.charCodeAt(i);
    return u8;
  }
  function u8ToB64u(u8) {
    var s = '';
    for (var i = 0; i < u8.length; i++) s += String.fromCharCode(u8[i]);
    return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
  }
  var wpo = [];
  var minterCache = { it: '', fn: null };
  window.__keepinSnapshot = function (id, interpreterJs, program, globalName) {
    try {
      var out = [];
      wpo = out;
      minterCache = { it: '', fn: null };
      new Function(interpreterJs)();
      var vm = window[globalName];
      if (!vm || typeof vm.a !== 'function') {
        KeepinBG.onError(id, 'BotGuard VM missing: ' + globalName);
        return;
      }
      var done = false;
      vm.a(program, function (snapFn) {
        if (done) return;
        done = true;
        try {
          snapFn(function (res) {
            KeepinBG.onResult(id, String(res || ''));
          }, [undefined, undefined, out, undefined]);
        } catch (e) {
          KeepinBG.onError(id, String(e && e.stack ? e.stack : e));
        }
      }, true, undefined, function () {}, [[], []]);
    } catch (e) {
      KeepinBG.onError(id, String(e && e.stack ? e.stack : e));
    }
  };
  window.__keepinMint = async function (id, integrityTokenB64, contentBinding) {
    try {
      if (!wpo || typeof wpo[0] !== 'function') {
        KeepinBG.onError(id, 'webPoSignalOutput not initialized');
        return;
      }
      var minter = (minterCache.it === integrityTokenB64 && minterCache.fn) ? minterCache.fn : null;
      if (!minter) {
        minter = await wpo[0](b64uToU8(integrityTokenB64));
        minterCache = { it: integrityTokenB64, fn: minter };
      }
      var out = await minter(new TextEncoder().encode(contentBinding));
      KeepinBG.onResult(id, u8ToB64u(out));
    } catch (e) {
      KeepinBG.onError(id, String(e && e.stack ? e.stack : e));
    }
  };
  KeepinBG.onReady(__LOAD__);
})();
</script>
</body>
</html>"""
}
