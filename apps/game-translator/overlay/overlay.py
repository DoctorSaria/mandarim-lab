#!/usr/bin/env python3
"""Wayland GTK3 + GtkLayerShell + WebKit2 frameless click-through HUD overlay."""

from __future__ import annotations

import argparse
import json
import signal
import sys

import cairo
import gi

gi.require_version("Gdk", "3.0")
gi.require_version("Gtk", "3.0")
gi.require_version("GtkLayerShell", "0.1")
gi.require_version("WebKit2", "4.1")

from gi.repository import Gdk, GLib, Gtk, GtkLayerShell, WebKit2  # type: ignore


class MandarimOverlayWindow:
    def __init__(self, url: str, game_id: str) -> None:
        self.url = url
        self.game_id = game_id
        self.mode = "above"
        self.region = {"x": 0, "y": 0, "w": 0, "h": 0}
        self.bar_height = 96
        self.extra_height = 0
        self.click_through = True
        self.is_visible = True
        self.fullscreen_ar = False
        self._restore_timer_id: int | None = None

        self.win = Gtk.Window()
        self.win.set_title(f"Mandarim HUD ({game_id})")
        self.win.set_decorated(False)
        self.win.set_app_paintable(True)
        self.win.set_accept_focus(False)

        screen = self.win.get_screen()
        visual = screen.get_rgba_visual()
        if visual is not None and screen.is_composited():
            self.win.set_visual(visual)

        GtkLayerShell.init_for_window(self.win)
        GtkLayerShell.set_namespace(self.win, "mandarim-hud")
        GtkLayerShell.set_layer(self.win, GtkLayerShell.Layer.OVERLAY)
        GtkLayerShell.set_keyboard_mode(self.win, GtkLayerShell.KeyboardMode.NONE)
        GtkLayerShell.set_exclusive_zone(self.win, 0)
        GtkLayerShell.set_anchor(self.win, GtkLayerShell.Edge.TOP, True)
        GtkLayerShell.set_anchor(self.win, GtkLayerShell.Edge.LEFT, True)

        ucm = WebKit2.UserContentManager()
        ucm.register_script_message_handler("hud")
        ucm.connect("script-message-received::hud", self.on_js_message)

        self.webview = WebKit2.WebView.new_with_user_content_manager(ucm)
        rgba = Gdk.RGBA(0.0, 0.0, 0.0, 0.0)
        self.webview.set_background_color(rgba)
        settings = self.webview.get_settings()
        settings.set_enable_developer_extras(False)
        settings.set_enable_write_console_messages_to_stdout(False)

        self.win.add(self.webview)
        self.win.connect("destroy", Gtk.main_quit)
        self.win.connect("realize", lambda *_: self.apply_click_through())
        self.win.connect("size-allocate", lambda *_: self.apply_click_through())

        self.apply_geometry()
        self.webview.load_uri(self.url)
        self.win.show_all()
        self.apply_click_through()

    def monitor_geometry(self) -> Gdk.Rectangle:
        display = Gdk.Display.get_default()
        if display is not None:
            mon = display.get_primary_monitor() or display.get_monitor(0)
            if mon is not None:
                return mon.get_geometry()
        rect = Gdk.Rectangle()
        rect.x, rect.y, rect.width, rect.height = 0, 0, 1920, 1080
        return rect

    def apply_click_through(self) -> None:
        """Apply empty Cairo input region in passive mode so fullscreen games never lose cursor/clicks."""
        if self.click_through:
            empty = cairo.Region()
            self.win.input_shape_combine_region(empty)
            gdk_win = self.win.get_window()
            if gdk_win is not None:
                gdk_win.input_shape_combine_region(empty, 0, 0)
            self.win.set_accept_focus(False)
            GtkLayerShell.set_keyboard_mode(self.win, GtkLayerShell.KeyboardMode.NONE)
        else:
            self.win.input_shape_combine_region(None)
            gdk_win = self.win.get_window()
            if gdk_win is not None:
                gdk_win.input_shape_combine_region(None, 0, 0)
            self.win.set_accept_focus(True)

    def push_monitor_geometry(self) -> None:
        mon = self.monitor_geometry()
        payload = json.dumps({"x": int(mon.x), "y": int(mon.y), "w": int(mon.width), "h": int(mon.height)})
        script = f"window.__mlabSetMonitor && window.__mlabSetMonitor({payload});"
        if hasattr(self.webview, "evaluate_javascript"):
            self.webview.evaluate_javascript(script, -1, None, None, None, None)
        else:
            self.webview.run_javascript(script, None, None, None)

    def apply_geometry(self) -> None:
        mon = self.monitor_geometry()
        if self.fullscreen_ar or self.mode == "inplace":
            width = max(640, int(mon.width))
            total_h = max(360, int(mon.height))
            self.win.set_size_request(width, total_h)
            self.win.resize(width, total_h)
            GtkLayerShell.set_margin(self.win, GtkLayerShell.Edge.LEFT, 0)
            GtkLayerShell.set_margin(self.win, GtkLayerShell.Edge.TOP, 0)
            self.apply_click_through()
            return

        reg = self.region or {}
        rx = int(reg.get("x", 0) or 0)
        ry = int(reg.get("y", 0) or 0)
        rw = int(reg.get("w", 0) or 0)
        rh = int(reg.get("h", 0) or 0)

        total_h = max(84, self.bar_height + self.extra_height)
        if rw > 0 and rh > 0:
            width = max(560, min(mon.width - 32, rw))
            if rw < 560:
                left = max(16, min(mon.width - width - 16, rx - (width - rw) // 2))
            else:
                left = max(16, min(mon.width - width - 16, rx))

            if self.mode == "cover":
                width = max(460, min(mon.width - 32, rw))
                total_h = max(total_h, rh)
                top = max(8, min(mon.height - total_h - 8, ry))
            else:
                top = max(12, ry - self.bar_height - 10)
                if top + total_h > mon.height - 8:
                    top = max(8, mon.height - total_h - 8)
        else:
            width = min(980, max(560, int(mon.width * 0.62)))
            left = max(16, (mon.width - width) // 2)
            top = max(12, mon.height - total_h - 48)

        self.win.set_size_request(width, total_h)
        self.win.resize(width, total_h)
        GtkLayerShell.set_margin(self.win, GtkLayerShell.Edge.LEFT, left)
        GtkLayerShell.set_margin(self.win, GtkLayerShell.Edge.TOP, top)
        self.apply_click_through()

    def on_js_message(self, _ucm: WebKit2.UserContentManager, js_res: WebKit2.JavascriptResult) -> None:
        try:
            raw = js_res.get_js_value().to_json(0)
            msg = json.loads(raw)
        except Exception:
            return

        mtype = msg.get("type")
        if mtype == "ready":
            self.push_monitor_geometry()
        elif mtype == "ar_fullscreen":
            next_ar = bool(msg.get("enabled", False))
            if next_ar != self.fullscreen_ar:
                self.fullscreen_ar = next_ar
                self.apply_geometry()
        elif mtype == "mode_region":
            self.mode = msg.get("mode", "above")
            self.region = msg.get("region") or self.region
            self.apply_geometry()
        elif mtype == "layout":
            self.bar_height = int(msg.get("barHeight", 96) or 96)
            self.extra_height = int(msg.get("extraHeight", 0) or 0)
            if not (self.fullscreen_ar or self.mode == "inplace"):
                self.apply_geometry()
        elif mtype == "click_through":
            self.click_through = bool(msg.get("enabled", True))
            self.apply_click_through()
        elif mtype == "visible":
            self.is_visible = bool(msg.get("visible", True))
            if self.is_visible:
                self.win.show_all()
                self.apply_click_through()
            else:
                self.win.hide()
        elif mtype == "focus":
            if self.click_through:
                return
            kb = GtkLayerShell.KeyboardMode.ON_DEMAND if msg.get("keyboard") else GtkLayerShell.KeyboardMode.NONE
            GtkLayerShell.set_keyboard_mode(self.win, kb)
        elif mtype == "hide_for_capture":
            if self._restore_timer_id is not None:
                GLib.source_remove(self._restore_timer_id)
                self._restore_timer_id = None
            self.win.hide()
            self._restore_timer_id = GLib.timeout_add(650, self._restore_window)
        elif mtype == "show_after_capture":
            if self._restore_timer_id is not None:
                GLib.source_remove(self._restore_timer_id)
                self._restore_timer_id = None
            self._restore_window()
        elif mtype == "close":
            Gtk.main_quit()

    def _restore_window(self) -> bool:
        self._restore_timer_id = None
        if self.is_visible:
            self.win.show_all()
            self.apply_click_through()
        return False


def main() -> None:
    parser = argparse.ArgumentParser(description="Mandarim Lab Wayland Overlay")
    parser.add_argument("--url", required=True)
    parser.add_argument("--game", default="default")
    args = parser.parse_args()

    GLib.unix_signal_add(GLib.PRIORITY_DEFAULT, signal.SIGTERM, Gtk.main_quit)
    GLib.unix_signal_add(GLib.PRIORITY_DEFAULT, signal.SIGINT, Gtk.main_quit)
    MandarimOverlayWindow(args.url, args.game)
    Gtk.main()


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        sys.exit(0)
