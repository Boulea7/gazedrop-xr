package dev.gazedrop.xr.ui

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.gazedrop.xr.R
import dev.gazedrop.xr.model.AppLocale

/**
 * T47: the locked native header brand mark — the original inbox letter-slot
 * identity as a deterministic vector (`gd_brand_mark`), matching the Web T07
 * header mark and the launcher artwork sourced from `brand/gazedrop.svg`.
 *
 * The mark is decorative next to the visible "GazeDrop" wordmark; the header
 * brand group owns the accessibility name. [contentDescription] is provided for
 * any standalone use.
 */
internal object BrandMark {
    const val RES_NAME = "gd_brand_mark"
    val headerRes: Int = R.drawable.gd_brand_mark
    const val HEADER_SIZE_DP = 36

    fun contentDescription(locale: AppLocale): String =
        locale.text("GazeDrop 收件槽标志", "GazeDrop inbox slot mark")
}

@Composable
internal fun HeaderBrandMark(
    locale: AppLocale,
    modifier: Modifier = Modifier,
    size: Dp = BrandMark.HEADER_SIZE_DP.dp,
) {
    Image(
        painter = painterResource(BrandMark.headerRes),
        contentDescription = BrandMark.contentDescription(locale),
        modifier = modifier.size(size),
    )
}
