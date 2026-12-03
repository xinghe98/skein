package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.RadioButton
import androidx.compose.material3.RadioButtonDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.BuildConfig
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.ZeroTelemetryPill
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.skeinColorsFor

@Composable
fun SettingsScreen(
    language: AppLanguage,
    theme: SkeinThemeId,
    demoMode: Boolean,
    isAnyHostSyncing: Boolean,
    schemaVersion: String,
    onSelectLanguage: (AppLanguage) -> Unit,
    onSelectTheme: (SkeinThemeId) -> Unit,
    onToggleDemoMode: (Boolean) -> Unit,
    onTriggerDemoSecurityAlert: () -> Unit,
    onToggleDemoSyncLockout: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(colors.headerBg)
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = stringResource(R.string.settings_title),
                color = colors.text,
                fontSize = 18.sp,
                fontWeight = FontWeight.SemiBold,
            )
            ZeroTelemetryPill()
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(colors.border),
        )

        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            // Language
            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = stringResource(R.string.settings_language_section),
                    color = colors.text,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.SemiBold,
                )
                LanguageOptionRow(
                    label = stringResource(R.string.settings_language_auto),
                    selected = language == AppLanguage.AUTO,
                    onClick = { onSelectLanguage(AppLanguage.AUTO) },
                )
                LanguageOptionRow(
                    label = stringResource(R.string.settings_language_en),
                    selected = language == AppLanguage.EN_US,
                    onClick = { onSelectLanguage(AppLanguage.EN_US) },
                )
                LanguageOptionRow(
                    label = stringResource(R.string.settings_language_zh),
                    selected = language == AppLanguage.ZH_CN,
                    onClick = { onSelectLanguage(AppLanguage.ZH_CN) },
                )
            }

            // Theme
            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = stringResource(R.string.settings_theme_section),
                    color = colors.text,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.SemiBold,
                )
                ThemeOptionRow(
                    themeId = SkeinThemeId.T3_DARK,
                    label = stringResource(R.string.settings_theme_t3_dark),
                    selected = theme == SkeinThemeId.T3_DARK,
                    onClick = { onSelectTheme(SkeinThemeId.T3_DARK) },
                )
                ThemeOptionRow(
                    themeId = SkeinThemeId.T3_LIGHT,
                    label = stringResource(R.string.settings_theme_t3_light),
                    selected = theme == SkeinThemeId.T3_LIGHT,
                    onClick = { onSelectTheme(SkeinThemeId.T3_LIGHT) },
                )
                ThemeOptionRow(
                    themeId = SkeinThemeId.EVERFOREST,
                    label = stringResource(R.string.settings_theme_everforest),
                    selected = theme == SkeinThemeId.EVERFOREST,
                    onClick = { onSelectTheme(SkeinThemeId.EVERFOREST) },
                )
                ThemeOptionRow(
                    themeId = SkeinThemeId.GRUVBOX,
                    label = stringResource(R.string.settings_theme_gruvbox),
                    selected = theme == SkeinThemeId.GRUVBOX,
                    onClick = { onSelectTheme(SkeinThemeId.GRUVBOX) },
                )
            }

            // Demo Preview
            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = stringResource(R.string.settings_demo_section),
                            color = colors.text,
                            fontSize = 14.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            text = stringResource(R.string.settings_demo_toggle),
                            color = colors.textMuted,
                            fontSize = 12.sp,
                        )
                    }
                    Switch(
                        checked = demoMode,
                        onCheckedChange = onToggleDemoMode,
                        colors = SwitchDefaults.colors(
                            checkedThumbColor = colors.accentText,
                            checkedTrackColor = colors.accent,
                        ),
                    )
                }
                Text(
                    text = stringResource(R.string.settings_demo_desc),
                    color = colors.textMuted,
                    fontSize = 12.sp,
                    lineHeight = 17.sp,
                )
                if (demoMode) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        OutlinedButton(
                            onClick = onTriggerDemoSecurityAlert,
                            modifier = Modifier.weight(1f),
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, colors.badgeDeletion.copy(alpha = 0.6f)),
                        ) {
                            Text(
                                text = stringResource(R.string.settings_demo_trigger_security),
                                color = colors.badgeDeletion,
                                fontSize = 11.sp,
                            )
                        }
                        OutlinedButton(
                            onClick = { onToggleDemoSyncLockout(!isAnyHostSyncing) },
                            modifier = Modifier.weight(1f),
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, colors.badgeWarning.copy(alpha = 0.7f)),
                        ) {
                            Text(
                                text = stringResource(
                                    if (isAnyHostSyncing) {
                                        R.string.settings_demo_clear_sync
                                    } else {
                                        R.string.settings_demo_trigger_sync
                                    },
                                ),
                                color = colors.badgeWarning,
                                fontSize = 11.sp,
                            )
                        }
                    }
                }
            }

            // Protocol & Privacy
            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = stringResource(R.string.settings_diagnostics_section),
                    color = colors.text,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.SemiBold,
                )
                Text(
                    text = stringResource(R.string.settings_schema_version, schemaVersion),
                    color = colors.text,
                    fontFamily = FontFamily.Monospace,
                    fontSize = 12.sp,
                )
                Text(
                    text = stringResource(
                        if (BuildConfig.HAS_GOMOBILE_AAR) {
                            R.string.settings_bridge_mode_aar
                        } else {
                            R.string.settings_bridge_mode_stub
                        },
                    ),
                    color = colors.textMuted,
                    fontFamily = FontFamily.Monospace,
                    fontSize = 12.sp,
                )
                Text(
                    text = stringResource(R.string.settings_privacy_note),
                    color = colors.textMuted,
                    fontSize = 12.sp,
                    lineHeight = 18.sp,
                )
            }

            Spacer(modifier = Modifier.height(12.dp))
        }
    }
}

@Composable
private fun LanguageOptionRow(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(6.dp),
        color = if (selected) colors.accent.copy(alpha = 0.12f) else colors.headerBg,
        border = BorderStroke(1.dp, if (selected) colors.accent else colors.border),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 10.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = label,
                color = colors.text,
                fontSize = 13.sp,
            )
            RadioButton(
                selected = selected,
                onClick = onClick,
                colors = RadioButtonDefaults.colors(selectedColor = colors.accent),
            )
        }
    }
}

@Composable
private fun ThemeOptionRow(
    themeId: SkeinThemeId,
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val previewPalette = skeinColorsFor(themeId)
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(6.dp),
        color = if (selected) colors.accent.copy(alpha = 0.12f) else colors.headerBg,
        border = BorderStroke(1.dp, if (selected) colors.accent else colors.border),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 10.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    Box(
                        modifier = Modifier
                            .size(14.dp)
                            .clip(CircleShape)
                            .background(previewPalette.background),
                    )
                    Box(
                        modifier = Modifier
                            .size(14.dp)
                            .clip(CircleShape)
                            .background(previewPalette.accent),
                    )
                }
                Text(
                    text = label,
                    color = colors.text,
                    fontSize = 13.sp,
                )
            }
            RadioButton(
                selected = selected,
                onClick = onClick,
                colors = RadioButtonDefaults.colors(selectedColor = colors.accent),
            )
        }
    }
}

@Preview(showBackground = true)
@Composable
private fun SettingsScreenPreview() {
    SkeinThemeProvider(themeId = SkeinThemeId.T3_DARK) {
        SettingsScreen(
            language = AppLanguage.AUTO,
            theme = SkeinThemeId.T3_DARK,
            demoMode = true,
            isAnyHostSyncing = false,
            schemaVersion = "v1",
            onSelectLanguage = {},
            onSelectTheme = {},
            onToggleDemoMode = {},
            onTriggerDemoSecurityAlert = {},
            onToggleDemoSyncLockout = {},
        )
    }
}
