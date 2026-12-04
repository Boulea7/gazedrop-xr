package dev.gazedrop.xr.ui

import dev.gazedrop.xr.ui.theme.GazeDropTokens
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * T27 spec guards: eye/hand reachable controls must keep a >= 60dp hit target
 * and decision rows a >= 20dp gap, and the gaze/hover highlight policy must
 * only light up enabled controls under focus or hover.
 */
class UiActionSpecTest {

    @Test
    fun hitTargetMeetsEyeHandMinimum() {
        assertTrue(
            "MinHitTarget should be at least 60dp, was ${GazeDropTokens.MinHitTarget.value}dp",
            GazeDropTokens.MinHitTarget.value >= 60f,
        )
        assertTrue(GazeDropTokens.MinHitTarget.value <= 64f)
    }

    @Test
    fun decisionActionSpacingMeetsMinimum() {
        assertTrue(
            "ActionSpacing should be at least 20dp, was ${GazeDropTokens.ActionSpacing.value}dp",
            GazeDropTokens.ActionSpacing.value >= 20f,
        )
    }

    @Test
    fun toneFollowsEnabledAndPrimary() {
        assertEquals(ActionTone.DISABLED, fileActionTone(enabled = false, primary = true))
        assertEquals(ActionTone.PRIMARY, fileActionTone(enabled = true, primary = true))
        assertEquals(ActionTone.SECONDARY, fileActionTone(enabled = true, primary = false))
    }

    @Test
    fun highlightRequiresEnabledAndFocusOrHover() {
        assertFalse(fileActionHighlighted(enabled = false, focused = true, hovered = true))
        assertFalse(fileActionHighlighted(enabled = true, focused = false, hovered = false))
        assertTrue(fileActionHighlighted(enabled = true, focused = true, hovered = false))
        assertTrue(fileActionHighlighted(enabled = true, focused = false, hovered = true))
        assertTrue(fileActionHighlighted(enabled = true, focused = true, hovered = true))
    }
}
