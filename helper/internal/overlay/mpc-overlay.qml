// On-screen label for the multiplayer campaign: connection, whose turn, players.
//
// It is a separate, click-through window drawn above the game by the desktop
// (Wayland layer shell), fed by the helper's status feed. Nothing is injected
// into the game. Needs a compositor with layer shell (KDE Plasma 6, Sway,
// Hyprland) and the layer-shell-qt QML module.
//
//   QT_QPA_PLATFORM=wayland qml6 tools/overlay/mpc-overlay.qml
//   QT_QPA_PLATFORM=wayland qml6 tools/overlay/mpc-overlay.qml -- http://127.0.0.1:8644
import QtQuick
import QtQuick.Window
import org.kde.layershell as LayerShell

Window {
    id: root
    property string feed: (Qt.application.arguments.length > 0
        && Qt.application.arguments[Qt.application.arguments.length - 1].startsWith("http"))
        ? Qt.application.arguments[Qt.application.arguments.length - 1] : "http://127.0.0.1:8644"
    property var status: ({ connected: false, show: true, headline: "Helper not running", detail: "", players: [], relay: "", error: "" })

    // Hidden while another window is in front of the game or the game is minimised.
    visible: root.status.show !== false
    color: "transparent"
    width: box.width + 24
    height: box.height + 24
    flags: Qt.FramelessWindowHint | Qt.WindowTransparentForInput | Qt.WindowDoesNotAcceptFocus

    LayerShell.Window.layer: LayerShell.Window.LayerOverlay
    LayerShell.Window.anchors: LayerShell.Window.AnchorTop
    LayerShell.Window.exclusionZone: -1
    LayerShell.Window.keyboardInteractivity: LayerShell.Window.KeyboardInteractivityNone
    LayerShell.Window.scope: "mpc-overlay"

    function refresh() {
        var xhr = new XMLHttpRequest()
        xhr.onreadystatechange = function () {
            if (xhr.readyState !== XMLHttpRequest.DONE)
                return
            if (xhr.status === 200) {
                try { root.status = JSON.parse(xhr.responseText); return } catch (e) {}
            }
            root.status = { connected: false, show: false, headline: "Helper not running", detail: "", players: [], relay: "", error: "" }
        }
        xhr.open("GET", root.feed + "/status.json")
        xhr.send()
    }

    Timer { interval: 2000; running: true; repeat: true; triggeredOnStart: true; onTriggered: root.refresh() }

    Rectangle {
        id: box
        x: 12
        y: 12
        width: col.width + 28
        height: col.height + 18
        radius: 8
        color: "#d81c1814"
        border.width: 1
        border.color: root.status.myTurn ? "#e0a070" : "#5a4c3c"

        Column {
            id: col
            x: 14
            y: 9
            spacing: 2

            Row {
                spacing: 8
                Rectangle {
                    width: 10; height: 10; radius: 5
                    anchors.verticalCenter: parent.verticalCenter
                    color: root.status.connected ? "#7fc08a" : "#e2867d"
                }
                Text {
                    text: root.status.headline
                    color: root.status.myTurn ? "#f0c090" : "#ece3d2"
                    font.pixelSize: 18
                    font.bold: true
                }
            }
            Text {
                visible: text.length > 0
                color: root.status.myTurn ? "#ece3d2" : "#c8bba6"
                font.pixelSize: 14
                text: root.status.detail || ""
            }
            Text {
                visible: text.length > 0
                color: "#a89a86"
                font.pixelSize: 13
                text: {
                    var names = []
                    for (var i = 0; i < root.status.players.length; i++) {
                        var p = root.status.players[i]
                        var label = p.name ? p.name + " (" + p.faction + ")" : p.faction
                        names.push(label + (p.you ? " - you" : "") + (p.inGame === false ? " (away)" : "") + (p.turn ? " ◀" : ""))
                    }
                    return names.join("   ·   ")
                }
            }
            Text {
                color: root.status.connected ? "#8f8372" : "#e2867d"
                font.pixelSize: 12
                text: root.status.connected
                    ? "Connected to " + root.status.relay.replace(/^https?:\/\//, "")
                    : "Not connected" + (root.status.error ? ": " + root.status.error : "")
            }
        }
    }
}
