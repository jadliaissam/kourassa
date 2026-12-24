package online.kourassa.app.ui.prof

import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import java.math.BigDecimal
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import online.kourassa.app.R
import online.kourassa.app.api.Choice
import online.kourassa.app.api.FormQuestion
import online.kourassa.app.api.SurveyForm
import online.kourassa.app.ui.kit.DangerButton
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.SecondaryButton
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii

// The rule editor of a survey question or page (web pages/SurveyLogic.tsx,
// survey-form.ts OPS): show or hide the item when all (or any) of some
// comparisons on earlier questions hold. It edits one level of comparisons;
// a rule with nested groups (made on the web) is kept as is and can only be
// removed. The rule stays the form model's JsonElement ({action, when}).

internal object SurveyRuleModel {
    /** The comparisons each question type takes (web OPS). */
    val OPS: Map<String, List<String>> = mapOf(
        "short_text" to listOf("equals", "not_equals", "in", "not_in", "is_empty", "is_not_empty"),
        "single_choice" to listOf("equals", "not_equals", "in", "not_in", "is_empty", "is_not_empty"),
        "email" to listOf("equals", "not_equals", "is_empty", "is_not_empty"),
        "number" to listOf("equals", "not_equals", "gt", "gte", "lt", "lte", "is_empty", "is_not_empty"),
        "rating" to listOf("equals", "not_equals", "gt", "gte", "lt", "lte", "is_empty", "is_not_empty"),
        "slider" to listOf("equals", "not_equals", "gt", "gte", "lt", "lte", "is_empty", "is_not_empty"),
        "date" to listOf("equals", "not_equals", "gt", "gte", "lt", "lte", "is_empty", "is_not_empty"),
        "time" to listOf("equals", "not_equals", "gt", "gte", "lt", "lte", "is_empty", "is_not_empty"),
        "datetime" to listOf("equals", "not_equals", "gt", "gte", "lt", "lte", "is_empty", "is_not_empty"),
        "multiple_choice" to listOf("contains", "not_contains", "is_empty", "is_not_empty"),
        "yes_no" to listOf("equals", "not_equals", "is_empty", "is_not_empty"),
        "long_text" to listOf("is_empty", "is_not_empty"),
        "url" to listOf("is_empty", "is_not_empty"),
        "phone" to listOf("is_empty", "is_not_empty"),
        "likert" to listOf("is_empty", "is_not_empty"),
        "ranking" to listOf("is_empty", "is_not_empty"),
    )

    private val NUMERIC = setOf("number", "rating", "slider")

    fun ops(type: String) = OPS[type].orEmpty()

    fun noValueOp(op: String?) = op == "is_empty" || op == "is_not_empty"

    /** The questions a rule can name: the ones that take an answer and have a key. */
    private fun answerable(q: FormQuestion) = q.type != "statement" && q.key.isNotEmpty()

    /** For a page's rule: the questions of the pages before it. */
    fun candidatesForPage(form: SurveyForm, pageIndex: Int): List<FormQuestion> =
        form.pages.take(pageIndex).flatMap { it.questions }.filter(::answerable)

    /** For a question's rule: those of the pages before, and the earlier ones of the same page. */
    fun candidatesForQuestion(form: SurveyForm, pageIndex: Int, questionIndex: Int): List<FormQuestion> =
        candidatesForPage(form, pageIndex) + form.pages.getOrNull(pageIndex)?.questions.orEmpty().take(questionIndex).filter(::answerable)

    private fun str(e: JsonElement?) = (e as? JsonPrimitive)?.takeIf { it.isString }?.contentOrNull

    private fun isComparison(c: JsonObject) = "all" !in c && "any" !in c

    fun action(rule: JsonObject) = str(rule["action"]) ?: "show"

    /** One comparison, or one flat group of comparisons. */
    fun isSimple(rule: JsonObject): Boolean {
        val w = rule["when"] as? JsonObject ?: return false
        if (isComparison(w)) return true
        val items = (w["all"] ?: w["any"]) as? JsonArray ?: return true
        return items.all { (it as? JsonObject)?.let(::isComparison) == true }
    }

    fun comparisons(rule: JsonObject): Pair<String, List<JsonObject>> {
        val w = rule["when"] as? JsonObject ?: return "all" to emptyList()
        if (isComparison(w)) return "all" to listOf(w)
        val any = w["any"] as? JsonArray
        return if (any != null) "any" to any.mapNotNull { it as? JsonObject } else "all" to ((w["all"] as? JsonArray)?.mapNotNull { it as? JsonObject }.orEmpty())
    }

    fun ruleOf(action: String, mode: String, items: List<JsonObject>): JsonObject {
        val w: JsonElement = if (items.size == 1) items[0] else JsonObject(mapOf(if (mode == "any") "any" to JsonArray(items) else "all" to JsonArray(items)))
        return JsonObject(mapOf("action" to JsonPrimitive(action), "when" to w))
    }

    /** A value to start a comparison with, for a question and an operator. */
    fun startValue(q: FormQuestion, op: String): JsonElement? {
        if (noValueOp(op)) return null
        if (op == "in" || op == "not_in") return JsonArray(q.options.take(1).map { JsonPrimitive(it.value) })
        return when {
            q.type == "single_choice" || q.type == "multiple_choice" -> JsonPrimitive(q.options.firstOrNull()?.value ?: "")
            q.type == "yes_no" -> JsonPrimitive(true)
            q.type in NUMERIC -> JsonPrimitive(0)
            else -> JsonPrimitive("")
        }
    }

    fun comparison(question: String, op: String, value: JsonElement?): JsonObject =
        JsonObject(buildMap<String, JsonElement> {
            put("question", JsonPrimitive(question))
            put("op", JsonPrimitive(op))
            if (value != null) put("value", value)
        })

    fun first(q: FormQuestion): JsonObject {
        val op = ops(q.type).firstOrNull() ?: "is_empty"
        return comparison(q.key, op, startValue(q, op))
    }

    fun question(c: JsonObject) = str(c["question"]).orEmpty()
    fun op(c: JsonObject) = str(c["op"]).orEmpty()

    fun isNumeric(type: String) = type in NUMERIC
}

private fun opLabel(op: String) = when (op) {
    "equals" -> R.string.surveys_op_equals
    "not_equals" -> R.string.surveys_op_not_equals
    "in" -> R.string.surveys_op_in
    "not_in" -> R.string.surveys_op_not_in
    "is_empty" -> R.string.surveys_op_is_empty
    "is_not_empty" -> R.string.surveys_op_is_not_empty
    "gt" -> R.string.surveys_op_gt
    "gte" -> R.string.surveys_op_gte
    "lt" -> R.string.surveys_op_lt
    "lte" -> R.string.surveys_op_lte
    "contains" -> R.string.surveys_op_contains
    else -> R.string.surveys_op_not_contains
}

/**
 * Adds, edits or removes the show/hide rule of a question or a page. [rule] is the
 * form model's `logic` (null: none); [candidates] the questions it may name
 * (SurveyRuleModel.candidatesForQuestion / candidatesForPage); [onChange] gives the
 * new `logic` (null when the rule is removed or its last comparison is).
 */
@Composable
fun SurveyLogicEditor(rule: JsonElement?, candidates: List<FormQuestion>, enabled: Boolean, onChange: (JsonElement?) -> Unit, modifier: Modifier = Modifier) {
    val c = KTheme.colors
    val usable = candidates.filter { SurveyRuleModel.ops(it.type).isNotEmpty() }
    val r = rule as? JsonObject
    if (r == null) {
        Column(modifier.testTag("survey-logic"), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            SecondaryButton(stringResource(R.string.surveys_logic_add), enabled = enabled && usable.isNotEmpty(), icon = R.drawable.ic_add, onClick = {
                onChange(SurveyRuleModel.ruleOf("show", "all", listOf(SurveyRuleModel.first(usable[0]))))
            })
            if (usable.isEmpty()) HintText(stringResource(R.string.surveys_logic_noEarlier))
        }
        return
    }
    if (!SurveyRuleModel.isSimple(r)) {
        Column(modifier.testTag("survey-logic"), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(stringResource(R.string.surveys_logic_complex), style = MaterialTheme.typography.bodySmall, color = c.fg)
            DangerButton(stringResource(R.string.surveys_logic_remove), enabled = enabled, onClick = { onChange(null) })
        }
        return
    }
    val (mode, items) = SurveyRuleModel.comparisons(r)
    val action = SurveyRuleModel.action(r)
    fun set(next: List<JsonObject>, nextMode: String = mode, nextAction: String = action) =
        onChange(if (next.isEmpty()) null else SurveyRuleModel.ruleOf(nextAction, nextMode, next))
    val byKey = usable.associateBy { it.key }
    Column(
        modifier.testTag("survey-logic").fillMaxWidth().border(1.dp, c.border, Radii.Control).padding(10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        AuthorSelect(
            stringResource(R.string.surveys_logic_action),
            listOf(Choice("show", stringResource(R.string.surveys_logic_show)), Choice("hide", stringResource(R.string.surveys_logic_hide))),
            action, enabled,
        ) { set(items, mode, it) }
        if (items.size > 1) AuthorSelect(
            stringResource(R.string.surveys_logic_mode),
            listOf(Choice("all", stringResource(R.string.surveys_logic_all)), Choice("any", stringResource(R.string.surveys_logic_any))),
            mode, enabled,
        ) { set(items, it) }
        items.forEachIndexed { i, cmp ->
            val key = SurveyRuleModel.question(cmp)
            val q = byKey[key]
            val op = SurveyRuleModel.op(cmp)
            fun patch(p: JsonObject) = set(items.mapIndexed { j, x -> if (j == i) p else x })
            Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    AuthorSelect(
                        stringResource(R.string.surveys_logic_question),
                        (if (q == null) listOf(Choice(key, key)) else emptyList()) + usable.map { Choice(it.key, it.label.trim().ifEmpty { it.key }) },
                        key, enabled, Modifier.weight(1f),
                    ) { picked -> byKey[picked]?.let { patch(SurveyRuleModel.first(it)) } }
                    IconAct(R.drawable.ic_close, stringResource(R.string.surveys_logic_removeComparison), enabled) { set(items.filterIndexed { j, _ -> j != i }) }
                }
                AuthorSelect(
                    stringResource(R.string.surveys_logic_op),
                    (if (q != null) SurveyRuleModel.ops(q.type) else emptyList()).map { Choice(it, stringResource(opLabel(it))) },
                    op, enabled && q != null,
                ) { next -> patch(SurveyRuleModel.comparison(key, next, if (q == null) null else SurveyRuleModel.startValue(q, next))) }
                if (q != null && !SurveyRuleModel.noValueOp(op)) {
                    RuleValueField(q, op, cmp["value"], enabled) { v -> patch(SurveyRuleModel.comparison(key, op, v)) }
                }
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            GhostButton(stringResource(R.string.surveys_logic_addComparison), enabled = enabled && usable.isNotEmpty() && items.size < 20, onClick = { set(items + SurveyRuleModel.first(usable[0])) })
            GhostButton(stringResource(R.string.surveys_logic_remove), enabled = enabled, onClick = { onChange(null) })
        }
    }
}

@Composable
private fun RuleValueField(q: FormQuestion, op: String, value: JsonElement?, enabled: Boolean, onChange: (JsonElement) -> Unit) {
    val label = stringResource(R.string.surveys_logic_value)
    if (op == "in" || op == "not_in") {
        val picked = (value as? JsonArray)?.mapNotNull { (it as? JsonPrimitive)?.contentOrNull }.orEmpty()
        Column {
            Text(label, style = MaterialTheme.typography.labelMedium, color = KTheme.colors.fgMuted)
            for (o in q.options) {
                CheckLine(o.label.ifEmpty { o.value }, o.value in picked, enabled) { on ->
                    val next = if (on) picked + o.value else picked - o.value
                    // At least one value stays chosen.
                    onChange(JsonArray((next.ifEmpty { picked }).map { JsonPrimitive(it) }))
                }
            }
        }
        return
    }
    when {
        q.type == "single_choice" || q.type == "multiple_choice" ->
            AuthorSelect(label, q.options.map { Choice(it.value, it.label.ifEmpty { it.value }) }, (value as? JsonPrimitive)?.contentOrNull.orEmpty(), enabled) { onChange(JsonPrimitive(it)) }
        q.type == "yes_no" -> {
            val yes = (value as? JsonPrimitive)?.booleanOrNull != false
            AuthorSelect(label, listOf(Choice("yes", stringResource(R.string.surveys_preview_yes)), Choice("no", stringResource(R.string.surveys_preview_no))), if (yes) "yes" else "no", enabled) { onChange(JsonPrimitive(it == "yes")) }
        }
        SurveyRuleModel.isNumeric(q.type) -> {
            val shown = (value as? JsonPrimitive)?.contentOrNull.orEmpty()
            var text by remember(q.key, op) { mutableStateOf(shown) }
            KTextField(text, { t ->
                text = t
                val n = t.trim().replace(',', '.')
                when {
                    n.isEmpty() -> onChange(JsonPrimitive(""))
                    Regex("^-?\\d+(\\.\\d+)?$").matches(n) -> onChange(JsonPrimitive(BigDecimal(n)))
                }
            }, label, enabled = enabled, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal))
        }
        else -> {
            val hint = when (q.type) {
                "date" -> "YYYY-MM-DD"
                "time" -> "HH:MM"
                "datetime" -> "YYYY-MM-DDTHH:MM"
                else -> null
            }
            KTextField((value as? JsonPrimitive)?.contentOrNull.orEmpty(), { onChange(JsonPrimitive(it)) }, label, hint = hint, enabled = enabled)
        }
    }
}
