import sys

try:
    import gi

    gi.require_version("Gdk", "4.0")
    gi.require_version("Gtk", "4.0")
    gi.require_version("WebKit", "6.0")
    from gi.repository import Gdk, Gio, Gtk, WebKit
except (ImportError, ValueError) as error:
    sys.exit(f"Cursor++ Setup requires Python GObject, GTK 4, and WebKitGTK 6.0: {error}")


def activate(app):
    Gtk.Settings.get_default().set_property("gtk-application-prefer-dark-theme", True)
    window = Gtk.ApplicationWindow(application=app, title="Cursor++ Setup")
    window.set_default_size(1210, 765)

    view = WebKit.WebView(network_session=WebKit.NetworkSession.new_ephemeral())
    background = Gdk.RGBA()
    background.parse("#080b12")
    view.set_background_color(background)

    def decide_policy(_view, decision, decision_type):
        if decision_type == WebKit.PolicyDecisionType.NEW_WINDOW_ACTION:
            decision.ignore()
            return True
        if decision_type == WebKit.PolicyDecisionType.NAVIGATION_ACTION:
            destination = decision.get_navigation_action().get_request().get_uri()
            if destination != setup_url:
                decision.ignore()
                return True
        return False

    def load_failed(_view, _event, _uri, error):
        print(f"Cursor++ Setup web view: {error.domain} ({error.code})", file=sys.stderr)
        label = Gtk.Label(label="Could not load the local setup. Close this window and open Cursor++ Setup again.")
        label.set_wrap(True)
        label.set_margin_start(24)
        label.set_margin_end(24)
        window.set_child(label)
        return True

    view.connect("decide-policy", decide_policy)
    view.connect("load-failed", load_failed)
    window.set_child(view)
    view.load_uri(setup_url)
    window.present()


setup_url = sys.stdin.readline().strip()
application = Gtk.Application(application_id="dev.ccursor.Setup", flags=Gio.ApplicationFlags.NON_UNIQUE)
application.connect("activate", activate)
sys.exit(application.run([]))
