package online.kourassa.app.ui

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import online.kourassa.app.ui.dev.KitGallery
import online.kourassa.app.ui.theme.KourassaTheme
import online.kourassa.app.ui.theme.ThemeMode
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** The kit renders on a 320 dp phone at 200 % font, light and dark, French and Arabic (RTL). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w320dp-h640dp")
class KitGalleryTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun rendersInFrenchDark() {
        var mode: ThemeMode? = null
        compose.setContent {
            val d = LocalDensity.current
            CompositionLocalProvider(LocalDensity provides Density(d.density, fontScale = 2f)) {
                KourassaTheme(ThemeMode.Dark) {
                    KitGallery("0.1.0", ThemeMode.Dark, "", "fr", { mode = it }, {}, {})
                }
            }
        }
        compose.onNodeWithTag("kit-gallery").assertIsDisplayed()
        compose.onNodeWithText("Clair").performClick()
        assertEquals(ThemeMode.Light, mode)
        compose.onNodeWithContentDescription("Version 0.1.0").assertExists()
    }

    @Test
    @Config(qualifiers = "ar-w320dp-h640dp")
    fun rendersInArabicRightToLeft() {
        compose.setContent {
            CompositionLocalProvider(LocalLayoutDirection provides LayoutDirection.Rtl) {
                KourassaTheme(ThemeMode.Light, arabic = true) {
                    KitGallery("0.1.0", ThemeMode.Light, "rose", "ar", {}, {}, {})
                }
            }
        }
        compose.onNodeWithText("فاتح").assertExists()
        compose.onNodeWithContentDescription("الإصدار 0.1.0").assertExists()
    }
}
