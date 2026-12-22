package online.kourassa.app.ui.shell

import androidx.activity.compose.BackHandler
import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.heightIn
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import online.kourassa.app.i18n.trp
import online.kourassa.app.ui.notifications.NotificationsScreen
import online.kourassa.app.ui.student.ClassScreen
import online.kourassa.app.ui.student.StudentCalendar
import online.kourassa.app.ui.student.StudentClasses
import online.kourassa.app.ui.student.StudentToday
import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.ContentTransform
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.NavigationRail
import androidx.compose.material3.NavigationRailItem
import androidx.compose.material3.NavigationRailItemDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.VerticalDivider
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.Account
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.LogoTile
import online.kourassa.app.ui.me.MeScreen
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Motion
import online.kourassa.app.ui.theme.Tone
import online.kourassa.app.ui.theme.rememberReducedMotion
import online.kourassa.app.ui.theme.toneColors

const val TAG_BOTTOM_BAR = "nav-bottom-bar"
const val TAG_RAIL = "nav-rail"

/** A space's destination: its label, icon and the web page it mirrors (for "Open on the site"). */
enum class Dest(@StringRes val label: Int, @DrawableRes val icon: Int, val webPath: String) {
    StudentToday(R.string.mobile_today, R.drawable.ic_home, "/home"),
    StudentClasses(R.string.nav_classes, R.drawable.ic_school, "/home"),
    StudentCalendar(R.string.nav_calendar, R.drawable.ic_calendar, "/home/calendar"),
    StudentChat(R.string.chat_title, R.drawable.ic_chat, "/home"),
    ProfHome(R.string.nav_home, R.drawable.ic_home, "/workspace"),
    ProfClasses(R.string.nav_classes, R.drawable.ic_school, "/workspace/classes"),
    ProfCourses(R.string.nav_courses, R.drawable.ic_book, "/workspace/courses"),
    ProfCalendar(R.string.nav_calendar, R.drawable.ic_calendar, "/workspace/calendar"),
    AdminHome(R.string.nav_adminHome, R.drawable.ic_home, "/admin"),
    AdminOrgs(R.string.nav_orgs, R.drawable.ic_domain, "/admin/orgs"),
    AdminProfessors(R.string.nav_professors, R.drawable.ic_groups, "/admin/professors"),
    AdminAudit(R.string.nav_audit, R.drawable.ic_list, "/admin/audit"),
    Me(R.string.nav_me, R.drawable.ic_person, "/account"),
    More(R.string.mobile_more, R.drawable.ic_menu, "/account"),
}

/** The tabs of each space (docs/specs/mobile.md D4): students, professors, platform admins. */
fun tabsFor(account: Account): List<Dest> = when {
    account.isAdmin -> listOf(Dest.AdminHome, Dest.AdminOrgs, Dest.AdminProfessors, Dest.AdminAudit, Dest.More)
    account.isProfessor -> listOf(Dest.ProfHome, Dest.ProfClasses, Dest.ProfCourses, Dest.ProfCalendar, Dest.More)
    else -> listOf(Dest.StudentToday, Dest.StudentClasses, Dest.StudentCalendar, Dest.StudentChat, Dest.Me)
}

/**
 * The signed-in shell: bottom navigation on phones, a rail from 600 dp
 * (tablets, landscape), shared-axis X between tabs (none when animations are
 * off), each tab's saved state kept. Back returns to the first tab, then leaves.
 */
@Composable
fun RoleShell(
    graph: AppGraph,
    account: Account,
    offline: Boolean,
    settings: @Composable () -> Unit,
    openBell: Boolean = false,
    onBellOpened: () -> Unit = {},
    content: (@Composable (Dest) -> Unit)? = null,
) {
    val tabs = tabsFor(account)
    var tab by rememberSaveable(account.kind) { mutableStateOf(tabs.first()) }
    if (tab !in tabs) tab = tabs.first()
    // A student's open class (id to title), shown in place of Today or Classes.
    var openClass by rememberSaveable { mutableStateOf<Pair<String, String>?>(null) }
    // A professor's tool opened from More (search, surveys, projects…).
    var profTool by rememberSaveable { mutableStateOf<online.kourassa.app.ui.prof.ProfTool?>(null) }
    var adminTool by rememberSaveable { mutableStateOf<online.kourassa.app.ui.admin.AdminTool?>(null) }
    val shellScope = androidx.compose.runtime.rememberCoroutineScope()
    // The platform admin has no bell (docs/specs/notifications.md).
    val hasBell = !account.isAdmin
    var bell by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(openBell) {
        if (openBell) {
            if (hasBell) bell = true
            onBellOpened()
        }
    }
    AskNotificationPermission(enabled = hasBell && !account.impersonating)
    if (bell && hasBell) {
        BackHandler { bell = false }
        NotificationsScreen(graph, account, onBack = { bell = false })
        return
    }
    BackHandler(enabled = tab != tabs.first()) { tab = tabs.first() }
    val unread by graph.notifications.unread.collectAsStateWithLifecycle()
    val chatLive = online.kourassa.app.ui.common.rememberLiveRefresh(graph, "chat.*")
    val chatUnread = online.kourassa.app.ui.common.rememberLoaded(account.activeOrgId, refresh = chatLive) {
        if (Dest.StudentChat in tabs) graph.chatApi.unread() else online.kourassa.app.api.ApiResult.Ok(online.kourassa.app.api.UnreadTotals())
    }.value?.total ?: 0
    ShellLayout(tabs, tab, { tab = it }, badges = mapOf(Dest.StudentChat to chatUnread), topBar = {
        TopBar(title = stringResource(tab.label), bell = if (hasBell) unread else null, onBell = { bell = true })
    }, banner = {
        if (account.impersonating) {
            Banner("${tr(R.string.impersonation_banner_title)} ${tr(R.string.impersonation_banner_who)} ${account.name(false)}", Tone.Warning)
            online.kourassa.app.ui.kit.GhostButton(stringResource(R.string.impersonation_stop), onClick = {
                shellScope.launch {
                    graph.adminApi.stopImpersonation()
                    graph.session.refresh()
                }
            })
        }
        if (offline) Banner(stringResource(R.string.mobile_app_offline), Tone.Neutral)
    }) { d ->
        when (d) {
            Dest.Me, Dest.More -> {
                val t = profTool
                val at = adminTool
                if (account.isAdmin && at != null) {
                    online.kourassa.app.ui.admin.AdminToolScreen(graph, at, onBack = { adminTool = null })
                } else if (account.isProfessor && t != null) {
                    online.kourassa.app.ui.prof.ProfToolScreen(graph, t, onBack = { profTool = null }, onClass = { id, title ->
                        profTool = null
                        openClass = id to title
                        tab = Dest.ProfClasses
                    })
                } else {
                    MeScreen(
                        graph, account, settings,
                        tools = when {
                            account.isProfessor -> ({ online.kourassa.app.ui.prof.ProfToolLinks { profTool = it } })
                            account.isAdmin -> ({ online.kourassa.app.ui.admin.AdminToolLinks { adminTool = it } })
                            else -> null
                        },
                    )
                }
            }
            Dest.AdminHome -> if (content != null) content(d) else online.kourassa.app.ui.admin.AdminHomeScreen(graph, onAudit = { tab = Dest.AdminAudit })
            Dest.AdminOrgs -> if (content != null) content(d) else online.kourassa.app.ui.admin.AdminOrgs(graph, onImpersonated = { tab = tabs.first() })
            Dest.AdminProfessors -> if (content != null) content(d) else online.kourassa.app.ui.admin.AdminProfessors(graph, onImpersonated = { tab = tabs.first() })
            Dest.AdminAudit -> if (content != null) content(d) else online.kourassa.app.ui.admin.AdminAuditScreen(graph)
            else -> if (content != null) content(d) else SpaceScreen(graph, d, openClass, onOpenClass = { openClass = it })
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ShellLayout(
    tabs: List<Dest>,
    tab: Dest,
    onTab: (Dest) -> Unit,
    badges: Map<Dest, Int> = emptyMap(),
    topBar: @Composable () -> Unit = {},
    banner: @Composable () -> Unit = {},
    content: @Composable (Dest) -> Unit,
) {
    val colors = KTheme.colors
    val reduced = rememberReducedMotion()
    val holder = rememberSaveableStateHolder()
    val offset = with(LocalDensity.current) { 30.dp.roundToPx() }
    BoxWithConstraints(Modifier.fillMaxSize().background(colors.canvas)) {
        val rail = maxWidth >= 600.dp
        val body: @Composable (Modifier) -> Unit = { m ->
            Column(m) {
                topBar()
                Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp)) { banner() }
                AnimatedContent(
                    targetState = tab,
                    modifier = Modifier.weight(1f),
                    transitionSpec = { sharedAxisX(tabs.indexOf(targetState) > tabs.indexOf(initialState), reduced, offset) },
                    label = "tab",
                ) { t -> holder.SaveableStateProvider(t.name) { content(t) } }
            }
        }
        if (rail) {
            Row(Modifier.fillMaxSize()) {
                Rail(tabs, tab, onTab, badges)
                body(
                    Modifier.weight(1f).fillMaxHeight()
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Vertical + WindowInsetsSides.End))
                        .imePadding(),
                )
            }
        } else {
            val ime = WindowInsets.isImeVisible
            Column(Modifier.fillMaxSize()) {
                body(
                    Modifier.weight(1f)
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                        .imePadding(),
                )
                if (!ime) BottomBar(tabs, tab, onTab, badges)
            }
        }
    }
}

private fun sharedAxisX(forward: Boolean, reduced: Boolean, offsetPx: Int): ContentTransform {
    if (reduced) return EnterTransition.None togetherWith ExitTransition.None
    val sign = if (forward) 1 else -1
    return (slideInHorizontally(Motion.spec(false, Motion.SLOW_MS)) { sign * offsetPx } + fadeIn(Motion.spec(false, Motion.BASE_MS))) togetherWith
        (slideOutHorizontally(Motion.spec(false, Motion.SLOW_MS)) { -sign * offsetPx } + fadeOut(Motion.spec(false, Motion.FAST_MS)))
}

@Composable
private fun BottomBar(tabs: List<Dest>, tab: Dest, onTab: (Dest) -> Unit, badges: Map<Dest, Int> = emptyMap()) {
    val colors = KTheme.colors
    val dark = KTheme.isDark
    val brand = toneColors(Tone.Brand, colors, KTheme.brand, KTheme.accent, dark)
    val selected = colors.primaryFg
    Column {
        HorizontalDivider(color = colors.border, thickness = 1.dp)
        NavigationBar(
            Modifier.testTag(TAG_BOTTOM_BAR),
            containerColor = colors.surface,
            tonalElevation = 0.dp,
            // Gesture bar, 3-button bar and side cutouts (landscape notch).
            windowInsets = WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal),
        ) {
            for (t in tabs) {
                NavigationBarItem(
                    selected = t == tab,
                    onClick = { onTab(t) },
                    icon = { TabIcon(t, badges[t] ?: 0) },
                    label = { Text(stringResource(t.label), maxLines = 1) },
                    colors = NavigationBarItemDefaults.colors(
                        selectedIconColor = selected,
                        selectedTextColor = selected,
                        indicatorColor = brand.container,
                        unselectedIconColor = colors.fgMuted,
                        unselectedTextColor = colors.fgMuted,
                    ),
                )
            }
        }
    }
}

@Composable
private fun Rail(tabs: List<Dest>, tab: Dest, onTab: (Dest) -> Unit, badges: Map<Dest, Int> = emptyMap()) {
    val colors = KTheme.colors
    val dark = KTheme.isDark
    val brand = toneColors(Tone.Brand, colors, KTheme.brand, KTheme.accent, dark)
    val selected = colors.primaryFg
    Row {
        NavigationRail(
            modifier = Modifier.testTag(TAG_RAIL),
            containerColor = colors.surface,
            // Status and navigation bars plus a cutout on the start edge.
            windowInsets = WindowInsets.safeDrawing.only(WindowInsetsSides.Vertical + WindowInsetsSides.Start),
            header = { LogoTile(Modifier.padding(vertical = 12.dp)) },
        ) {
            for (t in tabs) {
                NavigationRailItem(
                    selected = t == tab,
                    onClick = { onTab(t) },
                    icon = { TabIcon(t, badges[t] ?: 0) },
                    label = { Text(stringResource(t.label), maxLines = 1) },
                    colors = NavigationRailItemDefaults.colors(
                        selectedIconColor = selected,
                        selectedTextColor = selected,
                        indicatorColor = brand.container,
                        unselectedIconColor = colors.fgMuted,
                        unselectedTextColor = colors.fgMuted,
                    ),
                )
            }
        }
        VerticalDivider(color = colors.border, thickness = 1.dp)
    }
}

/** The space's top bar: the tab's title and the bell with its unread badge ([bell] null: no bell). */
@Composable
private fun TopBar(title: String, bell: Int?, onBell: () -> Unit) {
    val c = KTheme.colors
    Row(
        Modifier.fillMaxWidth().heightIn(min = 56.dp).padding(start = 16.dp, end = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, style = MaterialTheme.typography.titleLarge, color = c.fg, modifier = Modifier.weight(1f).semantics { heading() })
        if (bell != null) {
            val label = when {
                bell <= 0 -> stringResource(R.string.notifications_bell)
                bell >= 100 -> stringResource(R.string.notifications_bellUnreadMany)
                else -> trp(R.plurals.notifications_bellUnread, bell)
            }
            IconButton(onClick = onBell, modifier = Modifier.testTag("bell").semantics { contentDescription = label }) {
                BadgedBox(badge = {
                    if (bell > 0) Badge(containerColor = c.primary, contentColor = c.fgOnBrand) { Text(if (bell >= 100) "99+" else bell.toString()) }
                }) {
                    Icon(painterResource(R.drawable.ic_notifications), contentDescription = null, tint = c.fgMuted)
                }
            }
        }
    }
}

/** Asks once for the notification permission (Android 13+), after sign-in. */
@Composable
private fun AskNotificationPermission(enabled: Boolean) {
    if (!enabled || Build.VERSION.SDK_INT < 33) return
    val context = LocalContext.current
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { }
    LaunchedEffect(Unit) {
        val prefs = context.getSharedPreferences("push", Context.MODE_PRIVATE)
        val granted = ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED
        if (!granted && !prefs.getBoolean("asked", false)) {
            prefs.edit().putBoolean("asked", true).apply()
            launcher.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }
}

/** What each destination shows; sections not built yet say so and open their web page. */
@Composable
private fun SpaceScreen(graph: AppGraph, d: Dest, openClass: Pair<String, String>?, onOpenClass: (Pair<String, String>?) -> Unit) {
    when (d) {
        Dest.StudentToday, Dest.StudentClasses -> {
            if (openClass != null) {
                ClassScreen(graph, openClass.first, openClass.second, onBack = { onOpenClass(null) })
            } else if (d == Dest.StudentToday) {
                StudentToday(graph, onClass = { onOpenClass(it.classId to it.title) })
            } else {
                StudentClasses(graph, onClass = { onOpenClass(it.classId to it.title) })
            }
        }
        Dest.ProfHome, Dest.ProfClasses -> {
            if (openClass != null) {
                online.kourassa.app.ui.prof.ProfClassScreen(graph, openClass.first, openClass.second, onBack = { onOpenClass(null) })
            } else if (d == Dest.ProfHome) {
                online.kourassa.app.ui.prof.ProfHome(graph, onClass = { onOpenClass(it.id to it.title) })
            } else {
                online.kourassa.app.ui.prof.ProfClasses(graph, onClass = { onOpenClass(it.id to it.title) })
            }
        }
        Dest.ProfCourses -> online.kourassa.app.ui.prof.ProfCourses(graph)
        Dest.ProfCalendar -> StudentCalendar(graph, professor = true)
        Dest.StudentCalendar -> StudentCalendar(graph)
        Dest.StudentChat -> online.kourassa.app.ui.chat.ChatHome(graph)
        else -> SoonScreen(graph, d)
    }
}

/** A tab's icon, with the unread count when there is one (its words are the tab's accessible name). */
@Composable
private fun TabIcon(t: Dest, count: Int) {
    val c = KTheme.colors
    if (count <= 0) {
        Icon(painterResource(t.icon), contentDescription = null)
        return
    }
    val words = if (count > 99) stringResource(R.string.chat_unreadMany) else pluralStringResource(R.plurals.chat_unread, count, count).replace("{count}", count.toString())
    BadgedBox(badge = { Badge(containerColor = c.danger, contentColor = c.fgOnDanger) { Text(if (count > 99) "99+" else count.toString()) } }, modifier = Modifier.semantics { contentDescription = words }) {
        Icon(painterResource(t.icon), contentDescription = null)
    }
}
