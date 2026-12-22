package online.kourassa.app.ui.markdown

import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import online.kourassa.app.ui.theme.KourassaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34])
class MarkdownTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun onlyWebAndMailLinks() {
        assertEquals("https://a.b", safeUrl(" https://a.b "))
        assertEquals("mailto:x@y.z", safeUrl("mailto:x@y.z"))
        assertNull(safeUrl("javascript:alert(1)"))
        assertNull(safeUrl("intent://x"))
        assertNull(safeUrl(null))
    }

    @Test
    fun rendersBlocksWithoutHtml() {
        compose.setContent {
            KourassaTheme {
                Markdown("# Titre\n\nUn **mot** et `code`.\n\n- un\n- deux\n\n<script>x</script>\n\n| a | b |\n|---|---|\n| 1 | 2 |")
            }
        }
        compose.onNodeWithText("Titre").assertIsDisplayed()
        compose.onNodeWithText("Un mot et code.").assertIsDisplayed()
        compose.onNodeWithText("deux").assertIsDisplayed()
        compose.onNodeWithText("2").assertIsDisplayed()
        assertEquals(0, compose.onAllNodes(androidx.compose.ui.test.hasText("script", substring = true)).fetchSemanticsNodes().size)
    }
}
