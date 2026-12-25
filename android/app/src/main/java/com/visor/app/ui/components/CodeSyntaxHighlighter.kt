package com.visor.app.ui.components

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight

/**
 * Lightweight, zero-dependency per-line syntax highlighter tailored to Visor's
 * Paper (light) & Carbon (dark) palettes. Designed to run cleanly inside LazyColumn
 * line items without allocating heavy ASTs for large source files.
 */
object CodeSyntaxHighlighter {

    data class Palette(
        val plain: Color,
        val keyword: Color,
        val string: Color,
        val comment: Color,
        val number: Color,
        val typeOrKey: Color,
        val annotation: Color,
        val diffAdd: Color,
        val diffDel: Color
    )

    val LightPalette = Palette(
        plain = Color(0xFF1F232C),
        keyword = Color(0xFFC73E1D),
        string = Color(0xFF157A42),
        comment = Color(0xFF8A8F9B),
        number = Color(0xFF0E639C),
        typeOrKey = Color(0xFF7B43A1),
        annotation = Color(0xFFB45309),
        diffAdd = Color(0xFF15803D),
        diffDel = Color(0xFFDC2626)
    )

    val DarkPalette = Palette(
        plain = Color(0xFFE4E8F1),
        keyword = Color(0xFFFF8A65),
        string = Color(0xFF6EE7B7),
        comment = Color(0xFF7B8394),
        number = Color(0xFF7DD3FC),
        typeOrKey = Color(0xFFD8B4FE),
        annotation = Color(0xFFFBBF24),
        diffAdd = Color(0xFF34D399),
        diffDel = Color(0xFFF87171)
    )

    private val commonKeywords = setOf(
        "if", "else", "for", "while", "do", "switch", "case", "default", "break", "continue",
        "return", "try", "catch", "finally", "throw", "throws", "new", "true", "false", "null", "nil", "none"
    )

    private val langKeywords: Map<String, Set<String>> = mapOf(
        "go" to (commonKeywords + setOf(
            "package", "import", "func", "var", "const", "type", "struct", "interface", "map", "chan",
            "go", "defer", "select", "range", "fallthrough", "iota", "make", "len", "cap", "append", "error", "string", "int", "int64", "bool", "byte"
        )),
        "kotlin" to (commonKeywords + setOf(
            "package", "import", "fun", "val", "var", "class", "data", "object", "interface", "sealed",
            "enum", "override", "private", "public", "internal", "protected", "suspend", "inline", "companion",
            "when", "is", "in", "as", "by", "this", "super", "init", "lateinit", "open", "abstract"
        )),
        "java" to (commonKeywords + setOf(
            "package", "import", "class", "interface", "enum", "extends", "implements", "public", "private",
            "protected", "static", "final", "void", "boolean", "int", "long", "double", "float", "char",
            "synchronized", "volatile", "abstract", "this", "super"
        )),
        "swift" to (commonKeywords + setOf(
            "import", "func", "let", "var", "struct", "class", "enum", "protocol", "extension", "guard",
            "defer", "async", "await", "actor", "private", "public", "internal", "fileprivate", "open",
            "init", "self", "Self", "where", "in", "is", "as", "mutating", "static"
        )),
        "javascript" to (commonKeywords + setOf(
            "function", "const", "let", "var", "class", "extends", "import", "export", "from", "async",
            "await", "typeof", "instanceof", "undefined", "this", "super", "of", "in", "yield", "delete"
        )),
        "typescript" to (commonKeywords + setOf(
            "function", "const", "let", "var", "class", "extends", "implements", "interface", "type", "enum",
            "import", "export", "from", "async", "await", "readonly", "public", "private", "protected",
            "typeof", "keyof", "as", "undefined", "this", "super", "of", "in", "string", "number", "boolean", "any", "void"
        )),
        "python" to (commonKeywords + setOf(
            "def", "class", "import", "from", "as", "pass", "lambda", "with", "yield", "async", "await",
            "elif", "except", "raise", "and", "or", "not", "in", "is", "global", "nonlocal", "True", "False", "None", "self"
        )),
        "rust" to (commonKeywords + setOf(
            "fn", "let", "mut", "pub", "struct", "enum", "impl", "trait", "mod", "use", "match", "loop",
            "async", "await", "move", "ref", "where", "unsafe", "extern", "crate", "self", "Self", "const", "static"
        )),
        "bash" to setOf(
            "if", "then", "else", "elif", "fi", "for", "in", "do", "done", "while", "case", "esac",
            "function", "local", "export", "return", "exit", "set", "echo", "printf", "cd", "true", "false"
        ),
        "sql" to setOf(
            "SELECT", "FROM", "WHERE", "INSERT", "INTO", "VALUES", "UPDATE", "SET", "DELETE", "CREATE",
            "TABLE", "ALTER", "DROP", "INDEX", "JOIN", "LEFT", "RIGHT", "INNER", "ON", "GROUP", "BY",
            "ORDER", "ASC", "DESC", "LIMIT", "OFFSET", "AND", "OR", "NOT", "NULL", "AS", "DISTINCT", "COUNT"
        )
    )

    private val hashCommentLangs = setOf("python", "ruby", "bash", "yaml", "toml", "ini", "properties", "dockerfile", "makefile")
    private val slashCommentLangs = setOf("go", "kotlin", "java", "swift", "javascript", "typescript", "rust", "c", "cpp", "csharp", "php", "css", "proto", "groovy")

    fun highlightLine(line: String, language: String, isDark: Boolean): AnnotatedString {
        val p = if (isDark) DarkPalette else LightPalette
        if (line.isEmpty()) return AnnotatedString("")
        val lang = language.lowercase().trim()

        // Diff lines
        if (lang == "diff") {
            val color = when {
                line.startsWith("+") && !line.startsWith("+++") -> p.diffAdd
                line.startsWith("-") && !line.startsWith("---") -> p.diffDel
                line.startsWith("@@") -> p.annotation
                else -> p.plain
            }
            return AnnotatedString(line, SpanStyle(color = color))
        }

        // JSON key/value highlighting
        if (lang == "json") {
            return highlightJsonLine(line, p)
        }

        // YAML key: value highlighting
        if (lang == "yaml") {
            return highlightYamlLine(line, p)
        }

        val keywords = langKeywords[lang] ?: if (lang in setOf("text", "log", "csv", "tsv", "")) emptySet() else commonKeywords
        val isSql = lang == "sql"
        val allowHashComment = lang in hashCommentLangs
        val allowSlashComment = lang in slashCommentLangs
        val allowSqlComment = isSql

        return buildAnnotatedString {
            var i = 0
            val n = line.length
            while (i < n) {
                val ch = line[i]

                // Line comments
                if ((allowSlashComment && ch == '/' && i + 1 < n && line[i + 1] == '/') ||
                    (allowHashComment && ch == '#') ||
                    (allowSqlComment && ch == '-' && i + 1 < n && line[i + 1] == '-')
                ) {
                    pushStyle(SpanStyle(color = p.comment, fontStyle = FontStyle.Italic))
                    append(line.substring(i))
                    pop()
                    break
                }

                // Annotations / decorators (@Composable, @SerializedName)
                if (ch == '@' && i + 1 < n && line[i + 1].isLetter()) {
                    var j = i + 1
                    while (j < n && (line[j].isLetterOrDigit() || line[j] == '_')) j++
                    pushStyle(SpanStyle(color = p.annotation))
                    append(line.substring(i, j))
                    pop()
                    i = j
                    continue
                }

                // Quoted string literals
                if (ch == '"' || ch == '\'' || (ch == '`' && lang in setOf("go", "javascript", "typescript", "bash"))) {
                    var j = i + 1
                    while (j < n) {
                        if (line[j] == '\\' && ch != '`' && j + 1 < n) {
                            j += 2
                            continue
                        }
                        if (line[j] == ch) {
                            j++
                            break
                        }
                        j++
                    }
                    pushStyle(SpanStyle(color = p.string))
                    append(line.substring(i, j))
                    pop()
                    i = j
                    continue
                }

                // Numbers
                if (ch.isDigit() && (i == 0 || !line[i - 1].isLetterOrDigit() && line[i - 1] != '_')) {
                    var j = i + 1
                    while (j < n && (line[j].isLetterOrDigit() || line[j] == '.' || line[j] == '_')) j++
                    pushStyle(SpanStyle(color = p.number))
                    append(line.substring(i, j))
                    pop()
                    i = j
                    continue
                }

                // Identifiers / keywords / PascalCase types
                if (ch.isLetter() || ch == '_') {
                    var j = i + 1
                    while (j < n && (line[j].isLetterOrDigit() || line[j] == '_')) j++
                    val word = line.substring(i, j)
                    val lookup = if (isSql) word.uppercase() else word
                    when {
                        keywords.contains(lookup) -> {
                            pushStyle(SpanStyle(color = p.keyword, fontWeight = FontWeight.Medium))
                            append(word)
                            pop()
                        }
                        word.length >= 2 && word[0].isUpperCase() && word.any { it.isLowerCase() } -> {
                            pushStyle(SpanStyle(color = p.typeOrKey))
                            append(word)
                            pop()
                        }
                        else -> append(word)
                    }
                    i = j
                    continue
                }

                append(ch)
                i++
            }
        }
    }

    private fun highlightJsonLine(line: String, p: Palette): AnnotatedString = buildAnnotatedString {
        var i = 0
        val n = line.length
        while (i < n) {
            val ch = line[i]
            if (ch == '"') {
                var j = i + 1
                while (j < n) {
                    if (line[j] == '\\' && j + 1 < n) {
                        j += 2
                        continue
                    }
                    if (line[j] == '"') {
                        j++
                        break
                    }
                    j++
                }
                // Check if followed by ':' -> JSON key
                var k = j
                while (k < n && line[k].isWhitespace()) k++
                val isKey = k < n && line[k] == ':'
                pushStyle(SpanStyle(color = if (isKey) p.typeOrKey else p.string))
                append(line.substring(i, j))
                pop()
                i = j
                continue
            }
            if (ch.isDigit() || (ch == '-' && i + 1 < n && line[i + 1].isDigit())) {
                var j = i + 1
                while (j < n && (line[j].isDigit() || line[j] in ".eE+-")) j++
                pushStyle(SpanStyle(color = p.number))
                append(line.substring(i, j))
                pop()
                i = j
                continue
            }
            if (ch.isLetter()) {
                var j = i + 1
                while (j < n && line[j].isLetter()) j++
                val word = line.substring(i, j)
                if (word in setOf("true", "false", "null")) {
                    pushStyle(SpanStyle(color = p.keyword, fontWeight = FontWeight.Medium))
                    append(word)
                    pop()
                } else {
                    append(word)
                }
                i = j
                continue
            }
            append(ch)
            i++
        }
    }

    private fun highlightYamlLine(line: String, p: Palette): AnnotatedString = buildAnnotatedString {
        val trimmed = line.trimStart()
        if (trimmed.startsWith("#")) {
            pushStyle(SpanStyle(color = p.comment, fontStyle = FontStyle.Italic))
            append(line)
            pop()
            return@buildAnnotatedString
        }
        val colonIdx = line.indexOf(':')
        if (colonIdx > 0 && (colonIdx + 1 == line.length || line[colonIdx + 1].isWhitespace())) {
            val keyPart = line.substring(0, colonIdx)
            val rest = line.substring(colonIdx)
            pushStyle(SpanStyle(color = p.typeOrKey, fontWeight = FontWeight.Medium))
            append(keyPart)
            pop()
            append(':')
            val valPart = rest.removePrefix(":")
            val valTrim = valPart.trim()
            when {
                valTrim in setOf("true", "false", "null", "~") -> {
                    pushStyle(SpanStyle(color = p.keyword))
                    append(valPart)
                    pop()
                }
                valTrim.isNotEmpty() && valTrim.all { it.isDigit() || it == '.' || it == '-' } -> {
                    pushStyle(SpanStyle(color = p.number))
                    append(valPart)
                    pop()
                }
                else -> append(valPart)
            }
            return@buildAnnotatedString
        }
        append(line)
    }
}
