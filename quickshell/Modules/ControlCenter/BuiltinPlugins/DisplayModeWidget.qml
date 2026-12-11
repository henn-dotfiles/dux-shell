import QtQuick
import qs.Common
import qs.Services
import qs.Modules.Plugins

PluginComponent {
    ccWidgetIcon: "screen_share"
    ccWidgetPrimaryText: I18n.tr("Display Mode")
    ccWidgetSecondaryText: DisplayModeService.mode === "custom" ? I18n.tr("Custom") : DisplayModeService.modes.find(m => m.key === DisplayModeService.mode)?.label ?? I18n.tr("No external display")
    ccWidgetIsActive: DisplayModeService.mode !== "none" && DisplayModeService.mode !== "extend"

    onCcWidgetToggled: {
        PopoutService.closeControlCenter();
        DisplayModeService.toggleDialog();
    }
}
