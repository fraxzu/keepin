package dev.mygo

import android.content.Context
import android.content.res.Configuration
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.text.InputType
import android.view.Gravity
import android.view.KeyEvent
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.EditText
import androidx.core.widget.doAfterTextChanged
import org.json.JSONObject

// MIUI's floating selection toolbar expects its source to be a TextView.
// Let Android own the text, cursor, selection handles and clipboard menu.
internal class KeepinLinkField(context: Context, private val viewId: Long) : EditText(context) {
    private var revision = 0L
    private var updating = false

    init {
        hint = "Tempel tautan video atau Shorts"
        contentDescription = "Tautan YouTube"
        setSingleLine(true)
        inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
        imeOptions = EditorInfo.IME_ACTION_GO or EditorInfo.IME_FLAG_NO_EXTRACT_UI or EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING
        importantForAutofill = IMPORTANT_FOR_AUTOFILL_NO
        isSaveEnabled = false
        textSize = 15f
        gravity = Gravity.CENTER_VERTICAL or Gravity.START
        val pad = (12 * resources.displayMetrics.density).toInt()
        setPadding(pad, 0, pad, 0)
        colors(resources.configuration)
        doAfterTextChanged { if (!updating) send(false) }
        setOnEditorActionListener { _, action, event ->
            if (action == EditorInfo.IME_ACTION_GO ||
                (event?.keyCode == KeyEvent.KEYCODE_ENTER && event.action == KeyEvent.ACTION_DOWN && event.repeatCount == 0)) {
                send(true)
                true
            } else false
        }
    }

    override fun onConfigurationChanged(config: Configuration) {
        super.onConfigurationChanged(config)
        colors(config)
    }

    private fun colors(config: Configuration) {
        val dark = (config.uiMode and Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES
        val density = resources.displayMetrics.density
        setTextColor(Color.parseColor(if (dark) "#E6E2DD" else "#231F1B"))
        setHintTextColor(Color.parseColor(if (dark) "#B2ABA5" else "#685F59"))
        background = GradientDrawable().apply {
            cornerRadius = density * 12
            setColor(Color.parseColor(if (dark) "#24211F" else "#F5F4F2"))
            setStroke(density.toInt().coerceAtLeast(1), Color.parseColor(if (dark) "#373431" else "#DCD8D4"))
        }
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
        isEnabled = !args.getBoolean("busy")
        if (!isEnabled || value.isEmpty()) {
            context.getSystemService(InputMethodManager::class.java).hideSoftInputFromWindow(windowToken, 0)
            clearFocus()
        }
    }
}
