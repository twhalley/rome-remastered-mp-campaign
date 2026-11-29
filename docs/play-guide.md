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

**Host**

1. Agree who plays which faction.
2. Start the helper, naming every human faction and your own:
   ```
   mpc-helper host -relay http://RELAY:8643 -humans romans_brutii,gauls,germans -me gauls
   ```
   It prints a room code. Send it to the other players.
3. In the game choose **New Game**, then **Multiplayer Campaign**, and start it. The Julii are the only choice on that screen whoever you are playing; the real choice of factions comes next.
4. Answer the setup messages (press End Turn to open each one). They ask about groups of factions first, then the factions in each group you said Yes to.
5. If nobody plays the Julii, press End Turn once more. The game moves on to the first human faction.

**Everyone else**

```
mpc-helper join -relay http://RELAY:8643 -room CODE -me germans
```

Faction names for `-humans` and `-me`: `romans_julii`, `romans_brutii`, `romans_scipii`, `macedon`, `egypt`, `seleucid`, `carthage`, `parthia`, `pontus`, `gauls`, `germans`, `britons`, `armenia`, `dacia`, `greek_cities`, `numidia`, `scythia`, `spain`, `thrace`.

## Each turn

**When the helper says "YOUR TURN"**

1. In the game choose Load Game (from the pause menu or the main menu) and load the save it names (it starts with "MP Autosave").
2. The map is hidden and a message asks whether you are the previous player. Answer **No**.
3. Press **End Turn**. The computer factions before you take their turns. If one makes you a diplomatic offer, answer it.
4. A "your turn" message arrives with the map still hidden. Answer **Yes** and play.

**When you have finished**

Press **End Turn**. The helper sends your turn on within a few seconds and says who is next. You can leave the game as it is: it shows the next player's turn message with the map hidden. When your turn comes round, load the new save from the pause menu.

## Good to know

- Your taxes are set automatically each turn. Building and recruitment are yours.
- On your own turn you fight battles as usual. Two players cannot command in the same battle: if you attack another player's army, the computer leads theirs. If a computer faction attacks a player who is not at the keyboard, the game resolves it automatically.
- The hidden map is a courtesy, not a lock: the minimap and the lists still show a little. Play with people you trust.
- Without the helper you can pass saves by hand: send the newest `save_Autosave … End.sav` from your saves folder to the next player.
- If the game is not in English, the helper will not recognise the autosave names. Start it with `-autosave-regex` and a pattern that matches your language's end-of-turn autosave.
