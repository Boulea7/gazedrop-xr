package dev.gazedrop.xr.model

import dev.gazedrop.xr.crypto.X25519CyberSigil.SIGIL_NAMES
import dev.gazedrop.xr.crypto.X25519CyberSigil.SIGIL_PALETTE

internal object PairingSymbols {
    // The indices are the same as the wire palette. A spoken name describes the shape on screen.
    private val labels = listOf(
        "菱形套菱形" to "diamond inside a diamond",
        "空心六边形" to "hollow hexagon",
        "空心上三角" to "hollow upward triangle",
        "指令键符号" to "Command symbol",
        "空心菱形" to "hollow diamond",
        "空心圆" to "hollow circle",
        "同心圆" to "concentric circles",
        "实心上三角" to "solid upward triangle",
        "空心下三角" to "hollow downward triangle",
        "实心菱形" to "solid diamond",
        "实心圆" to "solid circle",
        "实心四角星" to "solid four-pointed star",
        "空心四角星" to "hollow four-pointed star",
        "实心五角星" to "solid five-pointed star",
        "四瓣菱形" to "four-part diamond",
        "中心带点的菱形" to "diamond with a central dot",
    )

    private fun normalize(s: String) = s.filterNot { it.isWhitespace() || it == '\uFE0E' || it == '\uFE0F' }

    fun glyphs(raw: String): List<String> = normalize(raw).map { it.toString() }

    fun visible(raw: String, symbols: List<String>): String = when {
        raw.isNotBlank() -> raw
        symbols.size == 4 && symbols.all { normalize(it) in SIGIL_PALETTE } -> symbols.joinToString(" ")
        else -> ""
    }

    fun spoken(raw: String, symbols: List<String>, names: List<String>, locale: AppLocale): String {
        val glyphs = glyphs(visible(raw, symbols))
        val indices = glyphs.map(SIGIL_PALETTE::indexOf)
        val chinese = locale == AppLocale.ZH_CN
        if (indices.size != 4 || indices.any { it !in labels.indices } ||
            (symbols.isNotEmpty() && symbols.map(::normalize) != glyphs) ||
            (names.isNotEmpty() && names != indices.map(SIGIL_NAMES::get))) {
            return if (chinese) "配对码的符号名称无法核对，请对照两台设备上的符号。"
                else "Pairing code names unavailable. Compare the symbols on both devices."
        }
        return if (chinese) "配对码，从左到右，" + indices.joinToString("、") { labels[it].first } + "。"
            else "Pairing code, left to right, " + indices.joinToString(", ") { labels[it].second } + "."
    }
}
