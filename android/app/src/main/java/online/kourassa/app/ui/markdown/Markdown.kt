package online.kourassa.app.ui.markdown

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import org.commonmark.ext.gfm.strikethrough.Strikethrough
import org.commonmark.ext.gfm.strikethrough.StrikethroughExtension
import org.commonmark.ext.gfm.tables.TableBlock
import org.commonmark.ext.gfm.tables.TableCell
import org.commonmark.ext.gfm.tables.TableRow
import org.commonmark.ext.gfm.tables.TablesExtension
import org.commonmark.ext.task.list.items.TaskListItemMarker
import org.commonmark.ext.task.list.items.TaskListItemsExtension
import org.commonmark.node.BlockQuote
import org.commonmark.node.BulletList
import org.commonmark.node.Code
import org.commonmark.node.Emphasis
import org.commonmark.node.FencedCodeBlock
import org.commonmark.node.HardLineBreak
import org.commonmark.node.Heading
import org.commonmark.node.HtmlBlock
import org.commonmark.node.HtmlInline
import org.commonmark.node.Image
import org.commonmark.node.IndentedCodeBlock
import org.commonmark.node.Link
import org.commonmark.node.ListItem
import org.commonmark.node.Node
import org.commonmark.node.OrderedList
import org.commonmark.node.Paragraph
import org.commonmark.node.SoftLineBreak
import org.commonmark.node.StrongEmphasis
import org.commonmark.node.ThematicBreak
import org.commonmark.parser.Parser
import online.kourassa.app.ui.theme.KTheme

private val parser: Parser = Parser.builder()
    .extensions(listOf(TablesExtension.create(), StrikethroughExtension.create(), TaskListItemsExtension.create()))
    .build()

/** Only http(s) and mailto links are followed (as the web's sanitizer); others show as text. */
internal fun safeUrl(url: String?): String? = url?.trim()?.takeIf { it.startsWith("https://") || it.startsWith("http://") || it.startsWith("mailto:") }

/**
 * The web's Markdown (CommonMark + GFM tables, strikethrough, task lists),
 * drawn natively. Raw HTML is never rendered (shown as nothing, as the web's
 * sanitizer drops it); images show their alt text as a link.
 */
@Composable
fun Markdown(source: String, modifier: Modifier = Modifier) {
    val doc = remember(source) { parser.parse(source) }
    Column(modifier, verticalArrangement = Arrangement.spacedBy(10.dp)) {
        var child = doc.firstChild
        while (child != null) {
            Block(child)
            child = child.next
        }
    }
}

@Composable
private fun Block(node: Node) {
    val c = KTheme.colors
    val type = MaterialTheme.typography
    when (node) {
        is Heading -> Text(
            inline(node),
            style = when (node.level) { 1 -> type.headlineSmall; 2 -> type.titleLarge; 3 -> type.titleMedium; else -> type.titleSmall },
            color = c.fg,
            modifier = Modifier.semantics { heading() },
        )
        is Paragraph -> Text(inline(node), style = type.bodyLarge, color = c.fg)
        is BulletList, is OrderedList -> ListBlock(node)
        is BlockQuote -> Column(
            Modifier.fillMaxWidth().background(c.surfaceSunken).padding(start = 12.dp, top = 8.dp, bottom = 8.dp, end = 8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) { Children(node) }
        is FencedCodeBlock -> CodeBlock(node.literal.trimEnd())
        is IndentedCodeBlock -> CodeBlock(node.literal.trimEnd())
        is ThematicBreak -> HorizontalDivider(color = c.border)
        is TableBlock -> TableView(node)
        is HtmlBlock -> Unit
        else -> Children(node)
    }
}

@Composable
private fun Children(node: Node) {
    var child = node.firstChild
    while (child != null) {
        Block(child)
        child = child.next
    }
}

@Composable
private fun ListBlock(list: Node) {
    val c = KTheme.colors
    var n = (list as? OrderedList)?.markerStartNumber ?: 1
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        var item = list.firstChild
        while (item != null) {
            if (item is ListItem) {
                val task = item.firstChild as? TaskListItemMarker ?: item.firstChild?.firstChild as? TaskListItemMarker
                val marker = when {
                    task != null -> if (task.isChecked) "☑" else "☐"
                    list is OrderedList -> "${n++}."
                    else -> "•"
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(marker, style = MaterialTheme.typography.bodyLarge, color = c.fgMuted, modifier = Modifier.width(22.dp))
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) { Children(item) }
                }
            }
            item = item.next
        }
    }
}

@Composable
private fun CodeBlock(code: String) {
    val c = KTheme.colors
    Text(
        code,
        style = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace),
        color = c.fg,
        softWrap = false,
        modifier = Modifier.fillMaxWidth().background(c.surfaceSunken).horizontalScroll(rememberScrollState()).padding(12.dp),
    )
}

@Composable
private fun TableView(table: TableBlock) {
    val c = KTheme.colors
    val rows = mutableListOf<Pair<Boolean, List<TableCell>>>()
    fun collect(n: Node) {
        var x = n.firstChild
        while (x != null) {
            if (x is TableRow) {
                val cells = mutableListOf<TableCell>()
                var cell = x.firstChild
                while (cell != null) {
                    if (cell is TableCell) cells += cell
                    cell = cell.next
                }
                rows += (cells.firstOrNull()?.isHeader == true) to cells
            } else {
                collect(x)
            }
            x = x.next
        }
    }
    collect(table)
    Column(Modifier.horizontalScroll(rememberScrollState()).border(1.dp, c.border)) {
        for ((header, cells) in rows) {
            Row {
                for (cell in cells) {
                    Text(
                        inline(cell),
                        style = MaterialTheme.typography.bodyMedium.copy(fontWeight = if (header) FontWeight.SemiBold else FontWeight.Normal),
                        color = c.fg,
                        modifier = Modifier.width(140.dp).border(0.5.dp, c.border).padding(8.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun inline(node: Node): AnnotatedString {
    val c = KTheme.colors
    val linkStyle = TextLinkStyles(SpanStyle(color = c.primaryFg, textDecoration = TextDecoration.Underline))
    val codeBg = c.surfaceSunken
    return buildAnnotatedString {
        fun walk(n: Node) {
            var x = n.firstChild
            while (x != null) {
                when (x) {
                    is org.commonmark.node.Text -> append(x.literal)
                    is SoftLineBreak -> append(' ')
                    is HardLineBreak -> append('\n')
                    is Code -> withStyle(SpanStyle(fontFamily = FontFamily.Monospace, background = codeBg)) { append(x.literal) }
                    is Emphasis -> withStyle(SpanStyle(fontStyle = FontStyle.Italic)) { walk(x) }
                    is StrongEmphasis -> withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { walk(x) }
                    is Strikethrough -> withStyle(SpanStyle(textDecoration = TextDecoration.LineThrough)) { walk(x) }
                    is Link -> {
                        val url = safeUrl(x.destination)
                        if (url != null) withLink(LinkAnnotation.Url(url, linkStyle)) { walk(x) } else walk(x)
                    }
                    is Image -> {
                        val url = safeUrl(x.destination)
                        val alt = buildString { var t = x.firstChild; while (t != null) { if (t is org.commonmark.node.Text) append(t.literal); t = t.next } }.ifBlank { url ?: "" }
                        if (url != null) withLink(LinkAnnotation.Url(url, linkStyle)) { append(alt) } else append(alt)
                    }
                    is HtmlInline, is TaskListItemMarker -> Unit
                    else -> walk(x)
                }
                x = x.next
            }
        }
        walk(node)
    }
}
