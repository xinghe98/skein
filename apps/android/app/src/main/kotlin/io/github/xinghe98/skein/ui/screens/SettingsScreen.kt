package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.BuildConfig
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinTopBar
import io.github.xinghe98.skein.ui.components.ZeroTelemetryPill
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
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
        SkeinTopBar(
            title = stringResource(R.string.settings_title),
            actions = { ZeroTelemetryPill() },
        )

        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // Language (flat divider list inside a single card — no nested borders)
            SkeinOutlinedCard(
                modifier = Modifier.fillMaxWidth(),
                contentSpacing = 0.dp,
                contentPadding = PaddingValues(0.dp),
            ) {
                Text(
                    text = stringResource(R.string.settings_language_section),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                )
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(1.dp)
                        .background(colors.borderSubtle),
                )
                LanguageOptionRow(
                    label = stringResource(R.string.settings_language_auto),
                    selected = language == AppLanguage.AUTO,
                    onClick = { onSelectLanguage(AppLanguage.AUTO) },
                )
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 14.dp)
                        .height(1.dp)
                        .background(colors.borderSubtle),
                )
                LanguageOptionRow(
                    label = stringResource(R.string.settings_language_en),
                    selected = language == AppLanguage.EN_US,
                    onClick = { onSelectLanguage(AppLanguage.EN_US) },
                )
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 14.dp)
                        .height(1.dp)
                        .background(colors.borderSubtle),
                )
                LanguageOptionRow(
                    label = stringResource(R.string.settings_language_zh),
                    selected = language == AppLanguage.ZH_CN,
                    onClick = { onSelectLanguage(AppLanguage.ZH_CN) },
                )
            }

            // Theme 2x2 Visual Preview Grid
            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = stringResource(R.string.settings_theme_section),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    ThemePreviewTile(
                        themeId = SkeinThemeId.T3_DARK,
                        label = stringResource(R.string.settings_theme_t3_dark),
                        selected = theme == SkeinThemeId.T3_DARK,
                        onClick = { onSelectTheme(SkeinThemeId.T3_DARK) },
                        modifier = Modifier.weight(1f),
                    )
                    ThemePreviewTile(
                        themeId = SkeinThemeId.T3_LIGHT,
                        label = stringResource(R.string.settings_theme_t3_light),
                        selected = theme == SkeinThemeId.T3_LIGHT,
                        onClick = { onSelectTheme(SkeinThemeId.T3_LIGHT) },
                        modifier = Modifier.weight(1f),
                    )
                }
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    ThemePreviewTile(
                        themeId = SkeinThemeId.EVERFOREST,
                        label = stringResource(R.string.settings_theme_everforest),
                        selected = theme == SkeinThemeId.EVERFOREST,
                        onClick = { onSelectTheme(SkeinThemeId.EVERFOREST) },
                        modifier = Modifier.weight(1f),
                    )
                    ThemePreviewTile(
                        themeId = SkeinThemeId.GRUVBOX,
                        label = stringResource(R.string.settings_theme_gruvbox),
                        selected = theme == SkeinThemeId.GRUVBOX,
                        onClick = { onSelectTheme(SkeinThemeId.GRUVBOX) },
                        modifier = Modifier.weight(1f),
                    )
                }
            }

            // Demo Preview
            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Text(
                            text = stringResource(R.string.settings_demo_section),
                            color = colors.text,
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            text = stringResource(R.string.settings_demo_toggle),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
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
                    style = MaterialTheme.typography.bodySmall,
                )
                if (demoMode) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        OutlinedButton(
                            onClick = onTriggerDemoSecurityAlert,
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp),
                            shape = RoundedCornerShape(8.dp),
                            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 10.dp),
                            border = BorderStroke(1.dp, colors.badgeDeletion.copy(alpha = 0.7f)),
                            colors = skeinOutlinedButtonColors(contentColor = colors.badgeDeletion),
                        ) {
                            Text(
                                text = stringResource(R.string.settings_demo_trigger_security),
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        OutlinedButton(
                            onClick = { onToggleDemoSyncLockout(!isAnyHostSyncing) },
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp),
                            shape = RoundedCornerShape(8.dp),
                            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 10.dp),
                            border = BorderStroke(1.dp, colors.badgeWarning.copy(alpha = 0.75f)),
                            colors = skeinOutlinedButtonColors(contentColor = colors.badgeWarning),
                        ) {
                            Text(
                                text = stringResource(
                                    if (isAnyHostSyncing) {
                                        R.string.settings_demo_clear_sync
                                    } else {
                                        R.string.settings_demo_trigger_sync
                                    },
                                ),
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }

            // Protocol & Privacy (aligned key-value readout rows matching iOS)
            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = stringResource(R.string.settings_diagnostics_section),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    SettingsKeyValueRow(
                        label = stringResource(R.string.settings_protocol_label),
                        value = schemaVersion,
                        valueColor = colors.accent,
                    )
                    SettingsKeyValueRow(
                        label = stringResource(R.string.settings_transport_label),
                        value = stringResource(
                            if (BuildConfig.HAS_GOMOBILE_AAR) {
                                R.string.settings_transport_aar_value
                            } else {
                                R.string.settings_transport_stub_value
                            },
                        ),
                        valueColor = if (BuildConfig.HAS_GOMOBILE_AAR) colors.badgeSuccess else colors.textMuted,
                    )
                }
                Text(
                    text = stringResource(R.string.settings_privacy_note),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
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
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 48.dp)
            .background(if (selected) lerp(colors.surface, colors.accent, 0.12f) else Color.Transparent)
            .clickable(role = Role.RadioButton, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = label,
            color = if (selected) colors.accent else colors.text,
            style = MaterialTheme.typography.titleSmall,
            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (selected) {
            Icon(
                imageVector = Icons.Outlined.Check,
                contentDescription = null,
                tint = colors.accent,
                modifier = Modifier.size(18.dp),
            )
        }
    }
}

@Composable
private fun ThemePreviewTile(
    themeId: SkeinThemeId,
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val previewPalette = skeinColorsFor(themeId)
    val swatchBorder = colors.text.copy(alpha = 0.25f)

    Surface(
        onClick = onClick,
        modifier = modifier.defaultMinSize(minHeight = 64.dp),
        shape = RoundedCornerShape(8.dp),
        color = if (selected) lerp(colors.surface, colors.accent, 0.12f) else colors.surfaceInset,
        border = BorderStroke(
            width = if (selected) 1.5.dp else 1.dp,
            color = if (selected) colors.accent else colors.borderControl,
        ),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 10.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    Box(
                        modifier = Modifier
                            .size(14.dp)
                            .clip(CircleShape)
                            .background(previewPalette.background)
                            .border(1.dp, swatchBorder, CircleShape),
                    )
                    Box(
                        modifier = Modifier
                            .size(14.dp)
                            .clip(CircleShape)
                            .background(previewPalette.surface)
                            .border(1.dp, swatchBorder, CircleShape),
                    )
                    Box(
                        modifier = Modifier
                            .size(14.dp)
                            .clip(CircleShape)
                            .background(previewPalette.accent)
                            .border(1.dp, swatchBorder, CircleShape),
                    )
                }
                if (selected) {
                    Icon(
                        imageVector = Icons.Outlined.CheckCircle,
                        contentDescription = null,
                        tint = colors.accent,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }
            Text(
                text = label,
                color = if (selected) colors.accent else colors.text,
                style = MaterialTheme.typography.titleSmall,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun SettingsKeyValueRow(
    label: String,
    value: String,
    valueColor: Color,
) {
    val colors = SkeinTheme.colors
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = label,
            color = colors.textMuted,
            style = MaterialTheme.typography.bodySmall,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Text(
            text = value,
            color = valueColor,
            style = SkeinTypographyTokens.monoMedium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            textAlign = TextAlign.End,
            modifier = Modifier.weight(1f),
        )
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
