# yabai rules for cliptui. Sourced by yabairc from ~/.config/yabai/yabairc.d/
# (symlink this file there).
#
# The `tui clip` popup is a kitty window titled "tui-clip" ("clip" before): small, centered on
# screen, 1/10 wide, 11/96 tall = its 10 rows plus header/footer at kitty's
# font_size 10 (fewer rows if shorter). The preview is hidden at start; p
# shows it, and cliptui itself regrids the window (window_grid /
# preview_grid in ~/.config/cliptui/actions.toml), so keep this grid equal
# to window_grid.
#
# Translucency and blur aren't set here: cliptui sets its own kitty
# background opacity at startup (popup_opacity) and kitty blurs behind it
# (background_blur in kitty.conf). A window_created signal here raced kitty
# registering the window.
#
# Your catch-all kitty rule must exclude this title, e.g.
#   title!="^(...|(tui-)?clip$)"
yabai -m rule --add label="cliptui" app="^kitty" title="^(tui-)?clip$" grid=96:20:9:42:2:11
