package online.kourassa.app.ui.shell

import androidx.compose.material3.Text
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import online.kourassa.app.api.Account
import online.kourassa.app.ui.theme.KourassaTheme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** Each space gets its own tabs; phones get a bottom bar, wide screens a rail. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w360dp-h720dp")
class ShellLayoutTest {
    @get:Rule
    val compose = createComposeRule()

    private fun account(kind: String) = Account(id = "a", kind = kind, email = "a@b.c")

    @Test
    fun tabsPerSpace() {
        assertEquals(Dest.Me, tabsFor(account(Account.KIND_STUDENT)).last())
        assertEquals(Dest.ProfCourses, tabsFor(account(Account.KIND_PROFESSOR))[2])
        assertEquals(Dest.AdminOrgs, tabsFor(account(Account.KIND_ADMIN))[1])
        assertEquals(5, tabsFor(account(Account.KIND_ADMIN)).size)
    }

    @Test
    fun bottomBarOnPhones() {
        var tab = Dest.ProfHome
        compose.setContent {
            KourassaTheme {
                ShellLayout(tabsFor(account(Account.KIND_PROFESSOR)), tab, { tab = it }) { Text("screen ${it.name}") }
            }
        }
        compose.onNodeWithTag(TAG_BOTTOM_BAR).assertIsDisplayed()
        compose.onNodeWithText("screen ProfHome").assertIsDisplayed()
        compose.onNodeWithText("Cours").performClick()
        assertEquals(Dest.ProfCourses, tab)
    }

    @Test
    @Config(qualifiers = "w800dp-h480dp")
    fun railOnWideScreens() {
        compose.setContent {
            KourassaTheme {
                ShellLayout(tabsFor(account(Account.KIND_STUDENT)), Dest.StudentToday, {}) { Text("screen") }
            }
        }
        compose.onNodeWithTag(TAG_RAIL).assertIsDisplayed()
    }
}
