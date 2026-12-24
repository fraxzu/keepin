package dev.mygo

import android.content.Context
import android.content.res.Configuration
import android.graphics.Color
import android.graphics.Typeface
import android.text.InputType
import android.view.Gravity
import android.view.KeyEvent
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.EditText
import androidx.core.widget.doAfterTextChanged
import org.json.JSONObject

// The colors of the field, which follow those chosen in Keepin (Settings).
internal class KeepinFieldColors(val text: String, val hint: String, val fill: String) {
    companion object {
        fun of(o: JSONObject) = KeepinFieldColors(o.getString("text"), o.getString("hint"), o.getString("fill"))
    }
}

// MIUI's floating selection toolbar expects its source to be a TextView.
// Let Android own the text, cursor, selection handles and clipboard menu.
internal class KeepinLinkField(context: Context, private val viewId: Long, font: String) : EditText(context) {
    private var revision = 0L
    private var updating = false

    init {
        texts()
        setSingleLine(true)
        inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
        imeOptions = EditorInfo.IME_ACTION_GO or EditorInfo.IME_FLAG_NO_EXTRACT_UI or EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING
        importantForAutofill = IMPORTANT_FOR_AUTOFILL_NO
        isSaveEnabled = false
        textSize = 15f
        useFont(font)
        gravity = Gravity.CENTER_VERTICAL or Gravity.START
        setPadding(0, 0, 0, 0)
        colors()
        doAfterTextChanged { if (!updating) send(false) }
        setOnEditorActionListener { _, action, event ->
            if (action == EditorInfo.IME_ACTION_GO ||
                (event?.keyCode == KeyEvent.KEYCODE_ENTER && event.action == KeyEvent.ACTION_DOWN && event.repeatCount == 0)) {
                send(true)
                true
            } else false
        }
    }

    fun texts() {
        hint = KeepinTexts.hint
        contentDescription = KeepinTexts.field
    }

    // The file of the typeface chosen in Keepin; Android's own without one.
    fun useFont(path: String) {
        typeface = if (path.isEmpty()) Typeface.DEFAULT
        else runCatching { Typeface.createFromFile(path) }.getOrDefault(Typeface.DEFAULT)
    }

    override fun onConfigurationChanged(config: Configuration) {
        super.onConfigurationChanged(config)
        // Again, as a size is fixed in pixels at the text size it was set at.
        textSize = 15f
        colors(config)
    }

    fun colors(config: Configuration = resources.configuration) {
        // Below Android 12 MyGo keeps the theme chosen in Keepin by itself:
        // the configurations Android sends do not have it.
        val night = if (HostImpl.nightMode != 0) HostImpl.nightMode else config.uiMode and Configuration.UI_MODE_NIGHT_MASK
        val dark = night == Configuration.UI_MODE_NIGHT_YES
        val now = if (dark) KeepinTexts.dark else KeepinTexts.light
        setTextColor(Color.parseColor(now.text))
        setHintTextColor(Color.parseColor(now.hint))
        // The fill of the box MyGo draws around the field, with its icon and
        // buttons (linkField in view.go).
        setBackgroundColor(Color.parseColor(now.fill))
    }

    private fun send(submit: Boolean) {
        PluginHost.emit(KeepinPlugin.ID, "linkEdited", mapOf(
            "id" to viewId, "revision" to revision, "text" to text.toString(), "submit" to submit,
        ))
    }

    fun applyState(args: JSONObject) {
        val next = args.getLong("revision")
        if (viewId != args.getLong("id") || next <= revision) return
        revision = next
        val value = args.getString("text")
        if (value != text.toString()) {
            updating = true
            try {
                setText(value)
                setSelection(length())
            } finally {
                updating = false
            }
        }
        val keyboard = context.getSystemService(InputMethodManager::class.java)
        if (args.optBoolean("focus")) {
            requestFocus()
            keyboard.showSoftInput(this, 0)
        } else if (args.getBoolean("busy") || value.isEmpty()) {
            keyboard.hideSoftInputFromWindow(windowToken, 0)
            clearFocus()
        }
    }
}
