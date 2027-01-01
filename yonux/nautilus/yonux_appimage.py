import json
import os
import sys

import gi

gi.require_version("Gtk", "4.0")
from gi.repository import Gio, GLib, Gtk, Pango


def label():
    widget = Gtk.Label(wrap=True, max_width_chars=55, selectable=True)
    widget.set_wrap_mode(Pango.WrapMode.WORD_CHAR)
    return widget


class InstallWindow(Gtk.Window):
    def __init__(self, app, source):
        super().__init__(
            application=app,
            transient_for=app.get_active_window(),
            modal=True,
            title="Install with Yonux",
            default_width=460,
        )
        self.source = source
        self.reinstall = False
        self.installed_path = None

        content = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=12)
        content.set_margin_top(24)
        content.set_margin_bottom(24)
        content.set_margin_start(24)
        content.set_margin_end(24)
        self.set_child(content)

        self.icon = Gtk.Image(icon_name="application-x-executable", pixel_size=72)
        self.name_label = label()
        self.name_label.set_lines(2)
        self.name_label.set_ellipsize(Pango.EllipsizeMode.END)
        self.name_label.add_css_class("title-2")
        content.append(self.icon)
        content.append(self.name_label)

        details = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=6)
        self.source_label = label()
        self.destination_label = label()
        for title, value in (("Source", self.source_label), ("Destination", self.destination_label)):
            heading = Gtk.Label(label=title, xalign=0)
            heading.add_css_class("dim-label")
            value.set_xalign(0)
            details.append(heading)
            details.append(value)
        self.source_label.set_text(source)
        self.status = label()
        details.append(self.status)
        scroll = Gtk.ScrolledWindow(propagate_natural_height=True, max_content_height=300)
        scroll.set_policy(Gtk.PolicyType.NEVER, Gtk.PolicyType.AUTOMATIC)
        scroll.set_child(details)
        content.append(scroll)

        buttons = Gtk.Box(spacing=8, halign=Gtk.Align.END)
        self.spinner = Gtk.Spinner()
        self.dismiss = Gtk.Button(label="Close")
        self.dismiss.connect("clicked", lambda button: self.close())
        self.action = Gtk.Button(visible=False)
        self.action.add_css_class("suggested-action")
        self.action.connect("clicked", self.activate_action_button)
        buttons.append(self.spinner)
        buttons.append(self.dismiss)
        buttons.append(self.action)
        content.append(buttons)

    def start(self):
        self.present()
        self.run_yonux("inspect")

    def activate_action_button(self, button):
        if self.installed_path:
            try:
                Gio.Subprocess.new([self.installed_path], Gio.SubprocessFlags.NONE)
            except GLib.Error as error:
                self.fail(f"Could not open the AppImage: {error.message}")
                return
            self.close()
        else:
            self.run_yonux("install")

    def run_yonux(self, operation):
        installing = operation == "install"
        self.status.set_text("Installing AppImage…" if installing else "Inspecting AppImage…")
        self.action.set_visible(False)
        self.dismiss.set_sensitive(not installing)
        self.set_deletable(not installing)
        self.spinner.start()
        local = os.path.expanduser("~/.local/bin/yonux")
        args = [local if os.access(local, os.X_OK) else "yonux", "app-images", operation]
        if installing and self.reinstall:
            args.append("--reinstall")
        args.append(self.source)
        flags = Gio.SubprocessFlags.STDOUT_PIPE | Gio.SubprocessFlags.STDERR_PIPE
        try:
            process = Gio.Subprocess.new(args, flags)
            process.communicate_utf8_async(None, None, self.completed, installing)
        except GLib.Error as error:
            self.fail(error.message)

    def completed(self, process, result, installing):
        try:
            _, stdout, stderr = process.communicate_utf8_finish(result)
            if not self.get_visible():
                return
            if not process.get_successful():
                self.fail(stderr.strip() or "Yonux could not process this AppImage.")
                return
            info = json.loads(stdout)
            self.name_label.set_text(info["name"])
            self.source_label.set_text(info["source"])
            self.destination_label.set_text(info["destination"])
            if info["icon"]:
                self.icon.set_from_file(info["icon"])
            if installing:
                self.installed_path = info["destination"]
                self.status.set_text("AppImage installed successfully.")
                self.action.set_label("Open")
            else:
                self.reinstall = info["installed"]
                if self.reinstall:
                    question = "This exact AppImage is already installed. Reinstall it?"
                elif info["portable"]:
                    question = "Install this AppImage and copy its portable data? The original data stays where it is."
                else:
                    question = "Install this AppImage?"
                self.status.set_text(question)
                self.action.set_label("Reinstall" if self.reinstall else "Install")
        except GLib.Error as error:
            self.fail(error.message)
            return
        except (ValueError, KeyError, TypeError):
            self.fail("Yonux returned invalid AppImage information.")
            return
        self.finish()
        self.action.set_visible(True)

    def finish(self):
        self.spinner.stop()
        self.dismiss.set_sensitive(True)
        self.set_deletable(True)

    def fail(self, message):
        self.finish()
        self.status.add_css_class("error")
        self.status.set_text(message)


if __name__ == "__main__":
    source = os.path.abspath(sys.argv[1])
    app = Gtk.Application(flags=Gio.ApplicationFlags.NON_UNIQUE)
    app.connect("activate", lambda app: InstallWindow(app, source).start())
    sys.exit(app.run(sys.argv[:1]))
else:
    try:
        gi.require_version("Nautilus", "4.1")
    except ValueError:
        gi.require_version("Nautilus", "4.0")
    from gi.repository import GObject, Nautilus

    class YonuxAppImage(GObject.GObject, Nautilus.MenuProvider):
        def get_file_items(self, files):
            if len(files) != 1 or files[0].get_file_type() != Gio.FileType.REGULAR:
                return []
            location = files[0].get_location()
            if not location.has_uri_scheme("file"):
                return []
            path = location.get_path()
            if not path or not path.lower().endswith(".appimage"):
                return []
            item = Nautilus.MenuItem.new("Yonux::InstallAppImage", "Install with Yonux")
            item.connect("activate", self.install, path)
            return [item]

        def install(self, item, path):
            InstallWindow(Gtk.Application.get_default(), path).start()
