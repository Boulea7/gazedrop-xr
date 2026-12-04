package dev.gazedrop.xr.ui

import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * T23 guards for the narrow-window English button wrapping fix: the
 * accept/decline pair switches to a full-width stacked layout below the width
 * budget, including at fontScale 1.2 on a 390dp window.
 */
class ConsentButtonLayoutTest {

    @Test
    fun wideWindowUsesEqualRow() {
        assertEquals(ConsentButtonLayout.EQUAL_ROW, consentButtonLayout(availableWidthDp = 1132f, fontScale = 1f))
        assertEquals(ConsentButtonLayout.EQUAL_ROW, consentButtonLayout(availableWidthDp = 372f, fontScale = 1f))
    }

    @Test
    fun narrow390WindowStacksAtDefaultFontScale() {
        // 390dp window minus HUD padding (32*2) and card padding (22*2) = 282dp content.
        assertEquals(ConsentButtonLayout.STACKED, consentButtonLayout(availableWidthDp = 282f, fontScale = 1f))
    }

    @Test
    fun narrowWindowAtFontScale12Stacks() {
        assertEquals(ConsentButtonLayout.STACKED, consentButtonLayout(availableWidthDp = 282f, fontScale = 1.2f))
        // The budget grows with font scale, so a medium width that is a row at 1.0 stacks at 1.2.
        assertEquals(ConsentButtonLayout.STACKED, consentButtonLayout(availableWidthDp = 340f, fontScale = 1.2f))
    }

    @Test
    fun thresholdIsConsistentWithTokenSpacing() {
        // At fontScale 1 the row budget is two 150dp button minima plus the 20dp token gap.
        val budget = 2f * 150f + 20f
        assertEquals(ConsentButtonLayout.EQUAL_ROW, consentButtonLayout(availableWidthDp = budget, fontScale = 1f))
        assertEquals(ConsentButtonLayout.STACKED, consentButtonLayout(availableWidthDp = budget - 0.5f, fontScale = 1f))
    }
}
