package online.kourassa.app.ui.me

import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.RadioButtonDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.selection.selectable
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.Account
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.MyOrg
import online.kourassa.app.api.valueOrNull
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.kit.Avatar
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.KCard
import online.kourassa.app.ui.kit.SectionTitle
import online.kourassa.app.ui.kit.VersionCorner
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

/**
 * The account page (web /account, phone layout): who is signed in, the
 * institution switcher (professors in several), the look settings
 * ([settings]: theme, language, colours) and sign out.
 */
@Composable
fun MeScreen(graph: AppGraph, account: Account, settings: @Composable () -> Unit, tools: (@Composable () -> Unit)? = null) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    val arabic = account.locale == "ar"
    var orgs by remember { mutableStateOf<List<MyOrg>>(emptyList()) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var leaving by remember { mutableStateOf(false) }
    var section by androidx.compose.runtime.saveable.rememberSaveable { mutableStateOf<AccountSection?>(null) }
    section?.let { open ->
        AccountSectionScreen(graph, account, open, onBack = { section = null })
        return
    }
    LaunchedEffect(account.id) {
        if (account.isProfessor) graph.authApi.myOrgs().valueOrNull()?.let { orgs = it }
    }
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(start = 16.dp, end = 16.dp, top = 4.dp, bottom = 16.dp).testTag("me"),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Column(Modifier.fillMaxWidth().widthIn(max = 640.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
            // The redesign's profile card: avatar, name in the heading face, then who and where.
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(12.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Avatar(account.name(arabic), size = 46.dp)
                    Column(Modifier.weight(1f)) {
                        Text(account.name(arabic), style = MaterialTheme.typography.titleLarge.copy(fontSize = 16.sp), color = c.fg)
                        val org = orgs.firstOrNull { it.id == account.activeOrgId }?.name
                        Text(listOfNotNull(org, account.email).joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(top = 1.dp))
                    }
                }
            }
            AccountLinks(account, onOpen = { section = it })
            tools?.invoke()
            if (orgs.size > 1) {
                online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.mobile_switch_org), Modifier.padding(top = 4.dp))
                online.kourassa.app.ui.kit.GroupCard(orgs, Modifier.selectableGroup()) { o ->
                    val on = o.id == account.activeOrgId
                    Row(
                        Modifier.fillMaxWidth().heightIn(min = 54.dp)
                            .selectable(selected = on, role = Role.RadioButton, onClick = {
                                if (!on) scope.launch { failure = graph.session.switchOrg(o.id).takeIf { it !is ApiResult.Ok } }
                            })
                            .padding(horizontal = 14.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        online.kourassa.app.ui.kit.IconTile(R.drawable.ic_school, if (on) Tone.Brand else Tone.Neutral)
                        Text(o.name, style = MaterialTheme.typography.titleSmall, color = c.fg, modifier = Modifier.weight(1f))
                        RadioButton(selected = on, onClick = null, colors = RadioButtonDefaults.colors(selectedColor = c.primary))
                    }
                }
            }
            online.kourassa.app.ui.kit.SectionHeader(stringResource(R.string.mobile_settings_title), Modifier.padding(top = 4.dp))
            KCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(14.dp)) {
                settings()
            }
            DangerButton(
                stringResource(R.string.session_logout),
                onClick = {
                    leaving = true
                    scope.launch { graph.session.logout() }
                },
                modifier = Modifier.fillMaxWidth(),
                loading = leaving,
            )
            VersionCorner(graph.version, Modifier.align(Alignment.End))
        }
    }
}
