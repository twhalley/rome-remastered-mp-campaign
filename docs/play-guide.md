# Playing a multiplayer campaign

For two or more players, each with their own copy of Total War: ROME REMASTERED (patch 2.0.5). One player is the host.

## What everyone needs

1. **The mod.** Unzip `mp-campaign-mod.zip` so that the `mp-campaign` folder sits in the game's local mods folder:
   - Linux: `~/.local/share/feral-interactive/Total War ROME REMASTERED/Mods/My Mods/`
   - Windows (not yet checked): `%LOCALAPPDATA%\Feral Interactive\Total War ROME REMASTERED\Mods\My Mods\`
   - Linux only: the game reads this folder through a lower-case name. In the `Mods` folder run `ln -s "My Mods" "my mods"` once.
2. **The helper** for your system (`mpc-helper-…`), anywhere you like.
3. **The relay address** and, for everyone but the host, the **room code**. The host gives you both.

In the game's launcher, open the Mod Manager and tick "Multiplayer Campaign". Leave other campaign mods off.

## Starting

Everyone starts the helper with nothing after it:

```
mpc-helper -overlay
```

It opens its lobby page in your browser (<http://127.0.0.1:8644>). `-overlay` adds a small label over the game showing who is in, whose turn it is and whether you are connected (Windows and Linux).

**Host**

1. Under "Host a new campaign", give the campaign a name, enter your own name, pick your faction, enter the relay address and press **Open a room**.
2. Send the other players the room code shown on the page, and the relay address.
3. The page lists everyone as they join, with "ready" and "not in the game" beside each. Press **I am ready** yourself.
4. When everyone is ready and has the game open, choose **New Game**, then **Multiplayer Campaign** in the game, and start it. The Julii are the only choice on that screen whoever you are playing. The game already knows who is playing and starts with no questions.
5. If nobody plays the Julii, press End Turn once. The game moves on to the first human faction.

If the helper could not find the mod folder, or fewer than two players had joined, the game asks who is playing instead: groups of factions first, then the factions in each group you said Yes to.

**Everyone else**

1. Under "Join a campaign", paste the room code, enter your name, pick a faction and the relay address, and press **Join**. A faction someone else has taken is refused; pick another.
2. You can change faction on the page until the campaign starts. Press **I am ready** when you are.
3. Open the game and wait at its main menu. When the page says it is your turn, choose **Load Game** and load **Quicksave**. (Continue does not always pick the newest save.)

After the first turn has been sent, the players and factions are fixed.

**Coming back later**

Start the helper again: it carries on with your most recent campaign. "Back to my campaigns" on the page lists all of them, each with its players and whose turn it is; press **Resume** on the one you want. A relay keeps a campaign for 90 days after it was last used.

The same things can be done from the command line: `mpc-helper host -relay URL -me FACTION -name NAME` and `mpc-helper join -relay URL -room CODE -me FACTION -name NAME`. Faction names there: `romans_julii`, `romans_brutii`, `romans_scipii`, `macedon`, `egypt`, `seleucid`, `carthage`, `parthia`, `pontus`, `gauls`, `germans`, `britons`, `armenia`, `dacia`, `greek_cities`, `numidia`, `scythia`, `spain`, `thrace`.

## Each turn

**With the helper (the usual way)**

1. Play your turn and press **End Turn**. The helper sends it on within a few seconds.
2. Leave the game open and in front. Your screen shows the map's edge and a "Waiting for ..." message while the next player plays on their own machine. Do not press End Turn again; the game will not accept it while that message is waiting.
3. When their turn arrives, the helper loads it for you (the game's quick load, Ctrl+L) and presses End Turn for the player before you. The computer factions then move as usual, and you can watch them. If one makes you a diplomatic offer, answer it.
4. The map opens on your faction: play.

There are no questions to answer. The helper presses keys only while the game is the window in front; if you were in another window, switch back and it carries on. It uses the game's quick save slot, so do not keep a quick save of your own.

Joining a campaign from the main menu (your first turn, or after restarting the game): wait for the helper to say "YOUR TURN", then choose **Load Game** and load **Quicksave**. The helper does the rest.

On Linux this needs `xdotool` installed. Start the helper with `-auto=false` to do it by hand instead.

**By hand (no helper, or `-auto=false`)**

1. When it is your turn, choose Load Game (from the pause menu or the main menu) and load the save the helper names (it starts with "MP Autosave").
2. The map is hidden and a message asks whether you are the previous player. Answer **No**.
3. Press **End Turn**. The computer factions before you take their turns.
4. A "your turn" message arrives with the map still hidden. Answer **Yes** and play.
5. When you have finished, press **End Turn**.

## Good to know

- Your taxes are set automatically each turn. Building and recruitment are yours.
- On your own turn you fight battles as usual. Two players cannot command in the same battle: if you attack another player's army, the computer leads theirs. If a computer faction attacks a player who is not at the keyboard, the game resolves it automatically.
- The hidden map is a courtesy, not a lock: the minimap and the lists still show a little. Play with people you trust.
- Without the helper you can pass saves by hand: send the newest `save_Autosave … End.sav` from your saves folder to the next player.
- If the game is not in English, the helper will not recognise the autosave names. Start it with `-autosave-regex` and a pattern that matches your language's end-of-turn autosave.
