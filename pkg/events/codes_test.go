package events

import (
	"strings"
	"testing"
)

// TestCriticalEventCodes verifies that event codes critical for detection
// have the exact numeric values expected by the current Albion Online protocol.
// These values are derived from the upstream EventCodes.cs enum positions
// (commit 1540c458, 2026-10-12, game 10.0.4) and MUST NOT drift. If this test
// fails after editing codes.go, the const block order is wrong and packets
// will be misidentified.
//
// The central fix for the "stopped detecting loot/silver" bug is
// EventOtherGrabbedLoot == 278 (277 before the 2026 protocol sync added
// SetPartyNavigation/EndPartyNavigation; was 275 before adding
// MatchNewCombatRound and MatchEndCombatRound).
func TestCriticalEventCodes(t *testing.T) {
	cases := []struct {
		name     string
		code     EventCode
		expected int
	}{
		// Events before the 124 removal (unchanged)
		{"UpdateMoney", EventUpdateMoney, 81},
		{"UpdateFame", EventUpdateFame, 82},
		{"NewLoot", EventNewLoot, 98},

		// Shifted by -1 from the DebugAggroInfo removal at 124
		{"KilledPlayer", EventKilledPlayer, 163},
		{"Died", EventDied, 164},
		{"MatchTimeLineEventEvent", EventMatchTimeLineEventEvent, 170},

		// Events inserted in earlier fixes, also shifted by -1
		{"MatchNewCombatRound", EventMatchNewCombatRound, 171},
		{"MatchEndCombatRound", EventMatchEndCombatRound, 172},

		// Shifted by +1 total: -1 (124 removal) +2 (Set/EndPartyNavigation at 247)
		{"OtherGrabbedLoot (CENTRAL FIX)", EventOtherGrabbedLoot, 278},
		{"InCombatStateUpdate", EventInCombatStateUpdate, 277},

		// RedZone block, shifted by +2 total: -1 (124 removal) +2
		// (Set/EndPartyNavigation at 247) +1 (AceTokenEvent at 473)
		{"RedZonePlayerNotification", EventRedZonePlayerNotification, 476},
		{"RedZoneEventCheatCleanup", EventRedZoneEventCheatCleanup, 477},
		{"RedZoneFortressEventChestOpened", EventRedZoneFortressEventChestOpened, 478},
		{"RedZoneWorldEvent", EventRedZoneWorldEvent, 479},

		// Before the appended Dragon Area block (shifted by +4 total:
		// -1 removal +2 PartyNavigation +1 AceTokenEvent
		// +2 New/DestroyDynamicTileComposition at 570)
		{"FactionFortressCutoffFightCancelledByClusterOwnerChangeEvent",
			EventFactionFortressCutoffFightCancelledByClusterOwnerChangeEvent, 668},

		// Last pre-sync event, before the appended tail
		{"LosingCarriableObjectFinished", EventLosingCarriableObjectFinished, 686},

		// Boundary anchors for the 2026 insertions/removal
		{"DebugVariablesInfo", EventDebugVariablesInfo, 124},
		{"SetPartyNavigation", EventSetPartyNavigation, 247},
		{"AceTokenEvent", EventAceTokenEvent, 473},
		{"NewDynamicTileComposition", EventNewDynamicTileComposition, 570},
		{"InventoryFrozenSlotsUpdate (last)", EventInventoryFrozenSlotsUpdate, 711},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if int(tc.code) != tc.expected {
				t.Errorf("%s = %d, want %d (if this fails, the const block order is wrong)",
					tc.name, int(tc.code), tc.expected)
			}
		})
	}
}

// TestAllEventCodesGolden locks in the exact iota position AND the String()
// name for every single event code (712 entries). This is the comprehensive
// regression test: if ANY two codes are swapped, inserted, or removed in the
// wrong position in the const block, or if any map entry has a typo, this
// test will catch it. TestCriticalEventCodes above highlights key boundary
// points for documentation; this test provides full coverage.
func TestAllEventCodesGolden(t *testing.T) {
	golden := []struct {
		code EventCode
		name string
	}{
		{EventUnused, "Unused"},                                                             // 0
		{EventLeave, "Leave"},                                                               // 1
		{EventJoinFinished, "JoinFinished"},                                                 // 2
		{EventMove, "Move"},                                                                 // 3
		{EventTeleport, "Teleport"},                                                         // 4
		{EventChangeEquipment, "ChangeEquipment"},                                           // 5
		{EventHealthUpdate, "HealthUpdate"},                                                 // 6
		{EventHealthUpdates, "HealthUpdates"},                                               // 7
		{EventEnergyUpdate, "EnergyUpdate"},                                                 // 8
		{EventDamageShieldUpdate, "DamageShieldUpdate"},                                     // 9
		{EventCraftingFocusUpdate, "CraftingFocusUpdate"},                                   // 10
		{EventActiveSpellEffectsUpdate, "ActiveSpellEffectsUpdate"},                         // 11
		{EventResetCooldowns, "ResetCooldowns"},                                             // 12
		{EventAttack, "Attack"},                                                             // 13
		{EventCastStart, "CastStart"},                                                       // 14
		{EventChannelingUpdate, "ChannelingUpdate"},                                         // 15
		{EventCastCancel, "CastCancel"},                                                     // 16
		{EventCastTimeUpdate, "CastTimeUpdate"},                                             // 17
		{EventCastFinished, "CastFinished"},                                                 // 18
		{EventCastSpell, "CastSpell"},                                                       // 19
		{EventCastSpells, "CastSpells"},                                                     // 20
		{EventCastHit, "CastHit"},                                                           // 21
		{EventCastHits, "CastHits"},                                                         // 22
		{EventStoredTargetsUpdate, "StoredTargetsUpdate"},                                   // 23
		{EventChannelingEnded, "ChannelingEnded"},                                           // 24
		{EventAttackBuilding, "AttackBuilding"},                                             // 25
		{EventInventoryPutItem, "InventoryPutItem"},                                         // 26
		{EventInventoryDeleteItem, "InventoryDeleteItem"},                                   // 27
		{EventInventoryState, "InventoryState"},                                             // 28
		{EventNewCharacter, "NewCharacter"},                                                 // 29
		{EventNewEquipmentItem, "NewEquipmentItem"},                                         // 30
		{EventNewSiegeBannerItem, "NewSiegeBannerItem"},                                     // 31
		{EventNewSimpleItem, "NewSimpleItem"},                                               // 32
		{EventNewFurnitureItem, "NewFurnitureItem"},                                         // 33
		{EventNewKillTrophyItem, "NewKillTrophyItem"},                                       // 34
		{EventNewJournalItem, "NewJournalItem"},                                             // 35
		{EventNewLaborerItem, "NewLaborerItem"},                                             // 36
		{EventNewEquipmentItemLegendarySoul, "NewEquipmentItemLegendarySoul"},               // 37
		{EventNewSimpleHarvestableObject, "NewSimpleHarvestableObject"},                     // 38
		{EventNewSimpleHarvestableObjectList, "NewSimpleHarvestableObjectList"},             // 39
		{EventNewHarvestableObject, "NewHarvestableObject"},                                 // 40
		{EventNewTreasureDestinationObject, "NewTreasureDestinationObject"},                 // 41
		{EventTreasureDestinationObjectStatus, "TreasureDestinationObjectStatus"},           // 42
		{EventCloseTreasureDestinationObject, "CloseTreasureDestinationObject"},             // 43
		{EventNewSilverObject, "NewSilverObject"},                                           // 44
		{EventNewBuilding, "NewBuilding"},                                                   // 45
		{EventHarvestableChangeState, "HarvestableChangeState"},                             // 46
		{EventMobChangeState, "MobChangeState"},                                             // 47
		{EventFactionBuildingInfo, "FactionBuildingInfo"},                                   // 48
		{EventCraftBuildingInfo, "CraftBuildingInfo"},                                       // 49
		{EventRepairBuildingInfo, "RepairBuildingInfo"},                                     // 50
		{EventMeldBuildingInfo, "MeldBuildingInfo"},                                         // 51
		{EventConstructionSiteInfo, "ConstructionSiteInfo"},                                 // 52
		{EventPlayerBuildingInfo, "PlayerBuildingInfo"},                                     // 53
		{EventFarmBuildingInfo, "FarmBuildingInfo"},                                         // 54
		{EventTutorialBuildingInfo, "TutorialBuildingInfo"},                                 // 55
		{EventLaborerObjectInfo, "LaborerObjectInfo"},                                       // 56
		{EventLaborerObjectJobInfo, "LaborerObjectJobInfo"},                                 // 57
		{EventMarketPlaceBuildingInfo, "MarketPlaceBuildingInfo"},                           // 58
		{EventHarvestStart, "HarvestStart"},                                                 // 59
		{EventHarvestCancel, "HarvestCancel"},                                               // 60
		{EventHarvestFinished, "HarvestFinished"},                                           // 61
		{EventTakeSilver, "TakeSilver"},                                                     // 62
		{EventRemoveSilver, "RemoveSilver"},                                                 // 63
		{EventActionOnBuildingStart, "ActionOnBuildingStart"},                               // 64
		{EventActionOnBuildingCancel, "ActionOnBuildingCancel"},                             // 65
		{EventActionOnBuildingFinished, "ActionOnBuildingFinished"},                         // 66
		{EventItemRerollQualityFinished, "ItemRerollQualityFinished"},                       // 67
		{EventInstallResourceStart, "InstallResourceStart"},                                 // 68
		{EventInstallResourceCancel, "InstallResourceCancel"},                               // 69
		{EventInstallResourceFinished, "InstallResourceFinished"},                           // 70
		{EventCraftItemFinished, "CraftItemFinished"},                                       // 71
		{EventLogoutCancel, "LogoutCancel"},                                                 // 72
		{EventChatMessage, "ChatMessage"},                                                   // 73
		{EventChatSay, "ChatSay"},                                                           // 74
		{EventChatWhisper, "ChatWhisper"},                                                   // 75
		{EventChatMuted, "ChatMuted"},                                                       // 76
		{EventPlayEmote, "PlayEmote"},                                                       // 77
		{EventStopEmote, "StopEmote"},                                                       // 78
		{EventSystemMessage, "SystemMessage"},                                               // 79
		{EventUtilityTextMessage, "UtilityTextMessage"},                                     // 80
		{EventUpdateMoney, "UpdateMoney"},                                                   // 81
		{EventUpdateFame, "UpdateFame"},                                                     // 82
		{EventUpdateLearningPoints, "UpdateLearningPoints"},                                 // 83
		{EventUpdateReSpecPoints, "UpdateReSpecPoints"},                                     // 84
		{EventUpdateCurrency, "UpdateCurrency"},                                             // 85
		{EventUpdateFactionStanding, "UpdateFactionStanding"},                               // 86
		{EventUpdateStanding, "UpdateStanding"},                                             // 87
		{EventRespawn, "Respawn"},                                                           // 88
		{EventServerDebugLog, "ServerDebugLog"},                                             // 89
		{EventCharacterEquipmentChanged, "CharacterEquipmentChanged"},                       // 90
		{EventRegenerationHealthChanged, "RegenerationHealthChanged"},                       // 91
		{EventRegenerationEnergyChanged, "RegenerationEnergyChanged"},                       // 92
		{EventRegenerationMountHealthChanged, "RegenerationMountHealthChanged"},             // 93
		{EventRegenerationCraftingChanged, "RegenerationCraftingChanged"},                   // 94
		{EventRegenerationHealthEnergyComboChanged, "RegenerationHealthEnergyComboChanged"}, // 95
		{EventRegenerationPlayerComboChanged, "RegenerationPlayerComboChanged"},             // 96
		{EventDurabilityChanged, "DurabilityChanged"},                                       // 97
		{EventNewLoot, "NewLoot"},                                                           // 98
		{EventAttachItemContainer, "AttachItemContainer"},                                   // 99
		{EventDetachItemContainer, "DetachItemContainer"},                                   // 100
		{EventInvalidateItemContainer, "InvalidateItemContainer"},                           // 101
		{EventLockItemContainer, "LockItemContainer"},                                       // 102
		{EventGuildUpdate, "GuildUpdate"},                                                   // 103
		{EventGuildPlayerUpdated, "GuildPlayerUpdated"},                                     // 104
		{EventInvitedToGuild, "InvitedToGuild"},                                             // 105
		{EventGuildMemberWorldUpdate, "GuildMemberWorldUpdate"},                             // 106
		{EventUpdateMatchDetails, "UpdateMatchDetails"},                                     // 107
		{EventObjectEvent, "ObjectEvent"},                                                   // 108
		{EventNewMonolithObject, "NewMonolithObject"},                                       // 109
		{EventMonolithHasBannersPlacedUpdate, "MonolithHasBannersPlacedUpdate"},             // 110
		{EventNewOrbObject, "NewOrbObject"},                                                 // 111
		{EventNewCastleObject, "NewCastleObject"},                                           // 112
		{EventNewSpellEffectArea, "NewSpellEffectArea"},                                     // 113
		{EventUpdateSpellEffectArea, "UpdateSpellEffectArea"},                               // 114
		{EventNewChainSpell, "NewChainSpell"},                                               // 115
		{EventUpdateChainSpell, "UpdateChainSpell"},                                         // 116
		{EventNewTreasureChest, "NewTreasureChest"},                                         // 117
		{EventStartMatch, "StartMatch"},                                                     // 118
		{EventStartArenaMatchInfos, "StartArenaMatchInfos"},                                 // 119
		{EventEndArenaMatch, "EndArenaMatch"},                                               // 120
		{EventMatchUpdate, "MatchUpdate"},                                                   // 121
		{EventActiveMatchUpdate, "ActiveMatchUpdate"},                                       // 122
		{EventNewMob, "NewMob"},                                                             // 123
		{EventDebugVariablesInfo, "DebugVariablesInfo"},                                     // 124
		{EventDebugReputationInfo, "DebugReputationInfo"},                                   // 125
		{EventDebugDiminishingReturnInfo, "DebugDiminishingReturnInfo"},                     // 126
		{EventDebugSmartClusterQueueInfo, "DebugSmartClusterQueueInfo"},                     // 127
		{EventClaimOrbStart, "ClaimOrbStart"},                                               // 128
		{EventClaimOrbFinished, "ClaimOrbFinished"},                                         // 129
		{EventClaimOrbCancel, "ClaimOrbCancel"},                                             // 130
		{EventOrbUpdate, "OrbUpdate"},                                                       // 131
		{EventOrbClaimed, "OrbClaimed"},                                                     // 132
		{EventOrbReset, "OrbReset"},                                                         // 133
		{EventNewWarCampObject, "NewWarCampObject"},                                         // 134
		{EventNewMatchLootChestObject, "NewMatchLootChestObject"},                           // 135
		{EventNewArenaExit, "NewArenaExit"},                                                 // 136
		{EventGuildMemberTerritoryUpdate, "GuildMemberTerritoryUpdate"},                     // 137
		{EventInvitedMercenaryToMatch, "InvitedMercenaryToMatch"},                           // 138
		{EventClusterInfoUpdate, "ClusterInfoUpdate"},                                       // 139
		{EventForcedMovement, "ForcedMovement"},                                             // 140
		{EventForcedMovementCancel, "ForcedMovementCancel"},                                 // 141
		{EventCharacterStats, "CharacterStats"},                                             // 142
		{EventCharacterStatsKillHistory, "CharacterStatsKillHistory"},                       // 143
		{EventCharacterStatsDeathHistory, "CharacterStatsDeathHistory"},                     // 144
		{EventCharacterStatsKnockDownHistory, "CharacterStatsKnockDownHistory"},             // 145
		{EventCharacterStatsKnockedDownHistory, "CharacterStatsKnockedDownHistory"},         // 146
		{EventGuildStats, "GuildStats"},                                                     // 147
		{EventKillHistoryDetails, "KillHistoryDetails"},                                     // 148
		{EventItemKillHistoryDetails, "ItemKillHistoryDetails"},                             // 149
		{EventFullAchievementInfo, "FullAchievementInfo"},                                   // 150
		{EventFinishedAchievement, "FinishedAchievement"},                                   // 151
		{EventAchievementProgressInfo, "AchievementProgressInfo"},                           // 152
		{EventFullAchievementProgressInfo, "FullAchievementProgressInfo"},                   // 153
		{EventFullTrackedAchievementInfo, "FullTrackedAchievementInfo"},                     // 154
		{EventFullAutoLearnAchievementInfo, "FullAutoLearnAchievementInfo"},                 // 155
		{EventQuestGiverQuestOffered, "QuestGiverQuestOffered"},                             // 156
		{EventQuestGiverDebugInfo, "QuestGiverDebugInfo"},                                   // 157
		{EventConsoleEvent, "ConsoleEvent"},                                                 // 158
		{EventTimeSync, "TimeSync"},                                                         // 159
		{EventChangeAvatar, "ChangeAvatar"},                                                 // 160
		{EventChangeMountSkin, "ChangeMountSkin"},                                           // 161
		{EventGameEvent, "GameEvent"},                                                       // 162
		{EventKilledPlayer, "KilledPlayer"},                                                 // 163
		{EventDied, "Died"},                                                                 // 164
		{EventKnockedDown, "KnockedDown"},                                                   // 165
		{EventUnconcious, "Unconcious"},                                                     // 166
		{EventMatchPlayerJoinedEvent, "MatchPlayerJoinedEvent"},                             // 167
		{EventMatchPlayerStatsEvent, "MatchPlayerStatsEvent"},                               // 168
		{EventMatchPlayerStatsCompleteEvent, "MatchPlayerStatsCompleteEvent"},               // 169
		{EventMatchTimeLineEventEvent, "MatchTimeLineEventEvent"},                           // 170
		{EventMatchNewCombatRound, "MatchNewCombatRound"},                                   // 171
		{EventMatchEndCombatRound, "MatchEndCombatRound"},                                   // 172
		{EventMatchPlayerMainGearStatsEvent, "MatchPlayerMainGearStatsEvent"},               // 173
		{EventMatchPlayerChangedAvatarEvent, "MatchPlayerChangedAvatarEvent"},               // 174
		{EventInvitationPlayerTrade, "InvitationPlayerTrade"},                               // 175
		{EventPlayerTradeStart, "PlayerTradeStart"},                                         // 176
		{EventPlayerTradeCancel, "PlayerTradeCancel"},                                       // 177
		{EventPlayerTradeUpdate, "PlayerTradeUpdate"},                                       // 178
		{EventPlayerTradeFinished, "PlayerTradeFinished"},                                   // 179
		{EventPlayerTradeAcceptChange, "PlayerTradeAcceptChange"},                           // 180
		{EventMiniMapPing, "MiniMapPing"},                                                   // 181
		{EventMarketPlaceNotification, "MarketPlaceNotification"},                           // 182
		{EventDuellingChallengePlayer, "DuellingChallengePlayer"},                           // 183
		{EventNewDuellingPost, "NewDuellingPost"},                                           // 184
		{EventDuelStarted, "DuelStarted"},                                                   // 185
		{EventDuelEnded, "DuelEnded"},                                                       // 186
		{EventDuelDenied, "DuelDenied"},                                                     // 187
		{EventDuelRequestCanceled, "DuelRequestCanceled"},                                   // 188
		{EventDuelLeftArea, "DuelLeftArea"},                                                 // 189
		{EventDuelReEnteredArea, "DuelReEnteredArea"},                                       // 190
		{EventNewRealEstate, "NewRealEstate"},                                               // 191
		{EventMiniMapOwnedBuildingsPositions, "MiniMapOwnedBuildingsPositions"},             // 192
		{EventRealEstateListUpdate, "RealEstateListUpdate"},                                 // 193
		{EventGuildLogoUpdate, "GuildLogoUpdate"},                                           // 194
		{EventGuildLogoChanged, "GuildLogoChanged"},                                         // 195
		{EventPlaceableObjectPlace, "PlaceableObjectPlace"},                                 // 196
		{EventPlaceableObjectPlaceCancel, "PlaceableObjectPlaceCancel"},                     // 197
		{EventFurnitureObjectBuffProviderInfo, "FurnitureObjectBuffProviderInfo"},           // 198
		{EventFurnitureObjectCheatProviderInfo, "FurnitureObjectCheatProviderInfo"},         // 199
		{EventFarmableObjectInfo, "FarmableObjectInfo"},                                     // 200
		{EventNewUnreadMails, "NewUnreadMails"},                                             // 201
		{EventMailOperationPossible, "MailOperationPossible"},                               // 202
		{EventGuildLogoObjectUpdate, "GuildLogoObjectUpdate"},                               // 203
		{EventStartLogout, "StartLogout"},                                                   // 204
		{EventNewChatChannels, "NewChatChannels"},                                           // 205
		{EventJoinedChatChannel, "JoinedChatChannel"},                                       // 206
		{EventLeftChatChannel, "LeftChatChannel"},                                           // 207
		{EventRemovedChatChannel, "RemovedChatChannel"},                                     // 208
		{EventAccessStatus, "AccessStatus"},                                                 // 209
		{EventMounted, "Mounted"},                                                           // 210
		{EventMountStart, "MountStart"},                                                     // 211
		{EventMountCancel, "MountCancel"},                                                   // 212
		{EventNewTravelpoint, "NewTravelpoint"},                                             // 213
		{EventNewIslandAccessPoint, "NewIslandAccessPoint"},                                 // 214
		{EventNewExit, "NewExit"},                                                           // 215
		{EventUpdateHome, "UpdateHome"},                                                     // 216
		{EventUpdateChatSettings, "UpdateChatSettings"},                                     // 217
		{EventResurrectionOffer, "ResurrectionOffer"},                                       // 218
		{EventResurrectionReply, "ResurrectionReply"},                                       // 219
		{EventLootEquipmentChanged, "LootEquipmentChanged"},                                 // 220
		{EventUpdateUnlockedGuildLogos, "UpdateUnlockedGuildLogos"},                         // 221
		{EventUpdateUnlockedAvatars, "UpdateUnlockedAvatars"},                               // 222
		{EventUpdateUnlockedAvatarRings, "UpdateUnlockedAvatarRings"},                       // 223
		{EventUpdateUnlockedBuildings, "UpdateUnlockedBuildings"},                           // 224
		{EventNewIslandManagement, "NewIslandManagement"},                                   // 225
		{EventNewTeleportStone, "NewTeleportStone"},                                         // 226
		{EventCloak, "Cloak"},                                                               // 227
		{EventPartyInvitation, "PartyInvitation"},                                           // 228
		{EventPartyJoinRequest, "PartyJoinRequest"},                                         // 229
		{EventPartyJoined, "PartyJoined"},                                                   // 230
		{EventPartyDisbanded, "PartyDisbanded"},                                             // 231
		{EventPartyPlayerJoined, "PartyPlayerJoined"},                                       // 232
		{EventPartyChangedOrder, "PartyChangedOrder"},                                       // 233
		{EventPartyPlayerLeft, "PartyPlayerLeft"},                                           // 234
		{EventPartyLeaderChanged, "PartyLeaderChanged"},                                     // 235
		{EventPartyLootSettingChangedPlayer, "PartyLootSettingChangedPlayer"},               // 236
		{EventPartySilverGained, "PartySilverGained"},                                       // 237
		{EventPartyPlayerUpdated, "PartyPlayerUpdated"},                                     // 238
		{EventPartyInvitationAnswer, "PartyInvitationAnswer"},                               // 239
		{EventPartyJoinRequestAnswer, "PartyJoinRequestAnswer"},                             // 240
		{EventPartyMarkedObjectsUpdated, "PartyMarkedObjectsUpdated"},                       // 241
		{EventPartyOnClusterPartyJoined, "PartyOnClusterPartyJoined"},                       // 242
		{EventPartySetRoleFlag, "PartySetRoleFlag"},                                         // 243
		{EventPartyInviteOrJoinPlayerEquipmentInfo, "PartyInviteOrJoinPlayerEquipmentInfo"}, // 244
		{EventPartyReadyCheckUpdate, "PartyReadyCheckUpdate"},                               // 245
		{EventPartyFactionWarfareReinforcementSettingChangedPlayer, "PartyFactionWarfareReinforcementSettingChangedPlayer"},                 // 246
		{EventSetPartyNavigation, "SetPartyNavigation"},                                                                                     // 247
		{EventEndPartyNavigation, "EndPartyNavigation"},                                                                                     // 248
		{EventSpellCooldownUpdate, "SpellCooldownUpdate"},                                                                                   // 249
		{EventNewHellgateExitPortal, "NewHellgateExitPortal"},                                                                               // 250
		{EventNewExpeditionExit, "NewExpeditionExit"},                                                                                       // 251
		{EventNewExpeditionNarrator, "NewExpeditionNarrator"},                                                                               // 252
		{EventExitEnterStart, "ExitEnterStart"},                                                                                             // 253
		{EventExitEnterCancel, "ExitEnterCancel"},                                                                                           // 254
		{EventExitEnterFinished, "ExitEnterFinished"},                                                                                       // 255
		{EventNewQuestGiverObject, "NewQuestGiverObject"},                                                                                   // 256
		{EventFullQuestInfo, "FullQuestInfo"},                                                                                               // 257
		{EventQuestProgressInfo, "QuestProgressInfo"},                                                                                       // 258
		{EventQuestGiverInfoForPlayer, "QuestGiverInfoForPlayer"},                                                                           // 259
		{EventFullExpeditionInfo, "FullExpeditionInfo"},                                                                                     // 260
		{EventExpeditionQuestProgressInfo, "ExpeditionQuestProgressInfo"},                                                                   // 261
		{EventInvitedToExpedition, "InvitedToExpedition"},                                                                                   // 262
		{EventExpeditionRegistrationInfo, "ExpeditionRegistrationInfo"},                                                                     // 263
		{EventEnteringExpeditionStart, "EnteringExpeditionStart"},                                                                           // 264
		{EventEnteringExpeditionCancel, "EnteringExpeditionCancel"},                                                                         // 265
		{EventRewardGranted, "RewardGranted"},                                                                                               // 266
		{EventArenaRegistrationInfo, "ArenaRegistrationInfo"},                                                                               // 267
		{EventEnteringArenaStart, "EnteringArenaStart"},                                                                                     // 268
		{EventEnteringArenaCancel, "EnteringArenaCancel"},                                                                                   // 269
		{EventEnteringArenaLockStart, "EnteringArenaLockStart"},                                                                             // 270
		{EventEnteringArenaLockCancel, "EnteringArenaLockCancel"},                                                                           // 271
		{EventInvitedToArenaMatch, "InvitedToArenaMatch"},                                                                                   // 272
		{EventUsingHellgateShrine, "UsingHellgateShrine"},                                                                                   // 273
		{EventEnteringHellgateLockStart, "EnteringHellgateLockStart"},                                                                       // 274
		{EventEnteringHellgateLockCancel, "EnteringHellgateLockCancel"},                                                                     // 275
		{EventPlayerCounts, "PlayerCounts"},                                                                                                 // 276
		{EventInCombatStateUpdate, "InCombatStateUpdate"},                                                                                   // 277
		{EventOtherGrabbedLoot, "OtherGrabbedLoot"},                                                                                         // 278
		{EventTreasureChestUsingStart, "TreasureChestUsingStart"},                                                                           // 279
		{EventTreasureChestUsingFinished, "TreasureChestUsingFinished"},                                                                     // 280
		{EventTreasureChestUsingCancel, "TreasureChestUsingCancel"},                                                                         // 281
		{EventTreasureChestUsingOpeningComplete, "TreasureChestUsingOpeningComplete"},                                                       // 282
		{EventTreasureChestForceCloseInventory, "TreasureChestForceCloseInventory"},                                                         // 283
		{EventLocalTreasuresUpdate, "LocalTreasuresUpdate"},                                                                                 // 284
		{EventLootChestSpawnpointsUpdate, "LootChestSpawnpointsUpdate"},                                                                     // 285
		{EventPremiumChanged, "PremiumChanged"},                                                                                             // 286
		{EventPremiumExtended, "PremiumExtended"},                                                                                           // 287
		{EventPremiumLifeTimeRewardGained, "PremiumLifeTimeRewardGained"},                                                                   // 288
		{EventGoldPurchased, "GoldPurchased"},                                                                                               // 289
		{EventLaborerGotUpgraded, "LaborerGotUpgraded"},                                                                                     // 290
		{EventJournalGotFull, "JournalGotFull"},                                                                                             // 291
		{EventJournalFillError, "JournalFillError"},                                                                                         // 292
		{EventFriendRequest, "FriendRequest"},                                                                                               // 293
		{EventFriendRequestInfos, "FriendRequestInfos"},                                                                                     // 294
		{EventFriendInfos, "FriendInfos"},                                                                                                   // 295
		{EventFriendRequestAnswered, "FriendRequestAnswered"},                                                                               // 296
		{EventFriendOnlineStatus, "FriendOnlineStatus"},                                                                                     // 297
		{EventFriendRequestCanceled, "FriendRequestCanceled"},                                                                               // 298
		{EventFriendRemoved, "FriendRemoved"},                                                                                               // 299
		{EventFriendUpdated, "FriendUpdated"},                                                                                               // 300
		{EventPartyLootItems, "PartyLootItems"},                                                                                             // 301
		{EventPartyLootItemsRemoved, "PartyLootItemsRemoved"},                                                                               // 302
		{EventPartyLootItemTypesRemoved, "PartyLootItemTypesRemoved"},                                                                       // 303
		{EventReputationUpdate, "ReputationUpdate"},                                                                                         // 304
		{EventDefenseUnitAttackBegin, "DefenseUnitAttackBegin"},                                                                             // 305
		{EventDefenseUnitAttackEnd, "DefenseUnitAttackEnd"},                                                                                 // 306
		{EventDefenseUnitAttackDamage, "DefenseUnitAttackDamage"},                                                                           // 307
		{EventUnrestrictedPvpZoneUpdate, "UnrestrictedPvpZoneUpdate"},                                                                       // 308
		{EventUnrestrictedPvpZoneStatus, "UnrestrictedPvpZoneStatus"},                                                                       // 309
		{EventReputationImplicationUpdate, "ReputationImplicationUpdate"},                                                                   // 310
		{EventNewMountObject, "NewMountObject"},                                                                                             // 311
		{EventMountHealthUpdate, "MountHealthUpdate"},                                                                                       // 312
		{EventMountCooldownUpdate, "MountCooldownUpdate"},                                                                                   // 313
		{EventNewExpeditionAgent, "NewExpeditionAgent"},                                                                                     // 314
		{EventNewExpeditionCheckPoint, "NewExpeditionCheckPoint"},                                                                           // 315
		{EventExpeditionStartEvent, "ExpeditionStartEvent"},                                                                                 // 316
		{EventVoteEvent, "VoteEvent"},                                                                                                       // 317
		{EventRatingEvent, "RatingEvent"},                                                                                                   // 318
		{EventNewArenaAgent, "NewArenaAgent"},                                                                                               // 319
		{EventBoostFarmable, "BoostFarmable"},                                                                                               // 320
		{EventUseFunction, "UseFunction"},                                                                                                   // 321
		{EventNewPortalEntrance, "NewPortalEntrance"},                                                                                       // 322
		{EventNewPortalExit, "NewPortalExit"},                                                                                               // 323
		{EventNewRandomDungeonExit, "NewRandomDungeonExit"},                                                                                 // 324
		{EventWaitingQueueUpdate, "WaitingQueueUpdate"},                                                                                     // 325
		{EventPlayerMovementRateUpdate, "PlayerMovementRateUpdate"},                                                                         // 326
		{EventObserveStart, "ObserveStart"},                                                                                                 // 327
		{EventMinimapZergs, "MinimapZergs"},                                                                                                 // 328
		{EventMinimapSmartClusterZergs, "MinimapSmartClusterZergs"},                                                                         // 329
		{EventPaymentTransactions, "PaymentTransactions"},                                                                                   // 330
		{EventPerformanceStatsUpdate, "PerformanceStatsUpdate"},                                                                             // 331
		{EventOverloadModeUpdate, "OverloadModeUpdate"},                                                                                     // 332
		{EventDebugDrawEvent, "DebugDrawEvent"},                                                                                             // 333
		{EventRecordCameraMove, "RecordCameraMove"},                                                                                         // 334
		{EventRecordStart, "RecordStart"},                                                                                                   // 335
		{EventClaimPowerCrystalStart, "ClaimPowerCrystalStart"},                                                                             // 336
		{EventClaimPowerCrystalCancel, "ClaimPowerCrystalCancel"},                                                                           // 337
		{EventClaimPowerCrystalReset, "ClaimPowerCrystalReset"},                                                                             // 338
		{EventClaimPowerCrystalFinished, "ClaimPowerCrystalFinished"},                                                                       // 339
		{EventTerritoryClaimStart, "TerritoryClaimStart"},                                                                                   // 340
		{EventTerritoryClaimCancel, "TerritoryClaimCancel"},                                                                                 // 341
		{EventTerritoryClaimFinished, "TerritoryClaimFinished"},                                                                             // 342
		{EventTerritoryScheduleResult, "TerritoryScheduleResult"},                                                                           // 343
		{EventTerritoryUpgradeWithPowerCrystalResult, "TerritoryUpgradeWithPowerCrystalResult"},                                             // 344
		{EventReturningPowerCrystalStart, "ReturningPowerCrystalStart"},                                                                     // 345
		{EventReturningPowerCrystalFinished, "ReturningPowerCrystalFinished"},                                                               // 346
		{EventUpdateAccountState, "UpdateAccountState"},                                                                                     // 347
		{EventStartDeterministicRoam, "StartDeterministicRoam"},                                                                             // 348
		{EventGuildFullAccessTagsUpdated, "GuildFullAccessTagsUpdated"},                                                                     // 349
		{EventGuildAccessTagUpdated, "GuildAccessTagUpdated"},                                                                               // 350
		{EventGvgSeasonUpdate, "GvgSeasonUpdate"},                                                                                           // 351
		{EventGvgSeasonCheatCommand, "GvgSeasonCheatCommand"},                                                                               // 352
		{EventSeasonPointsByKillingBooster, "SeasonPointsByKillingBooster"},                                                                 // 353
		{EventFishingStart, "FishingStart"},                                                                                                 // 354
		{EventFishingCast, "FishingCast"},                                                                                                   // 355
		{EventFishingCatch, "FishingCatch"},                                                                                                 // 356
		{EventFishingFinished, "FishingFinished"},                                                                                           // 357
		{EventFishingCancel, "FishingCancel"},                                                                                               // 358
		{EventNewFloatObject, "NewFloatObject"},                                                                                             // 359
		{EventNewFishingZoneObject, "NewFishingZoneObject"},                                                                                 // 360
		{EventFishingMiniGame, "FishingMiniGame"},                                                                                           // 361
		{EventSteamAchievementCompleted, "SteamAchievementCompleted"},                                                                       // 362
		{EventUpdatePuppet, "UpdatePuppet"},                                                                                                 // 363
		{EventChangeFlaggingFinished, "ChangeFlaggingFinished"},                                                                             // 364
		{EventNewOutpostObject, "NewOutpostObject"},                                                                                         // 365
		{EventOutpostUpdate, "OutpostUpdate"},                                                                                               // 366
		{EventOutpostClaimed, "OutpostClaimed"},                                                                                             // 367
		{EventOverChargeEnd, "OverChargeEnd"},                                                                                               // 368
		{EventOverChargeStatus, "OverChargeStatus"},                                                                                         // 369
		{EventPartyFinderFullUpdate, "PartyFinderFullUpdate"},                                                                               // 370
		{EventPartyFinderUpdate, "PartyFinderUpdate"},                                                                                       // 371
		{EventPartyFinderApplicantsUpdate, "PartyFinderApplicantsUpdate"},                                                                   // 372
		{EventPartyFinderEquipmentSnapshot, "PartyFinderEquipmentSnapshot"},                                                                 // 373
		{EventPartyFinderJoinRequestDeclined, "PartyFinderJoinRequestDeclined"},                                                             // 374
		{EventNewUnlockedPersonalSeasonRewards, "NewUnlockedPersonalSeasonRewards"},                                                         // 375
		{EventPersonalSeasonPointsGained, "PersonalSeasonPointsGained"},                                                                     // 376
		{EventPersonalSeasonPastSeasonDataEvent, "PersonalSeasonPastSeasonDataEvent"},                                                       // 377
		{EventMatchLootChestOpeningStart, "MatchLootChestOpeningStart"},                                                                     // 378
		{EventMatchLootChestOpeningFinished, "MatchLootChestOpeningFinished"},                                                               // 379
		{EventMatchLootChestOpeningCancel, "MatchLootChestOpeningCancel"},                                                                   // 380
		{EventNotifyCrystalMatchReward, "NotifyCrystalMatchReward"},                                                                         // 381
		{EventCrystalRealmFeedback, "CrystalRealmFeedback"},                                                                                 // 382
		{EventNewLocationMarker, "NewLocationMarker"},                                                                                       // 383
		{EventNewTutorialBlocker, "NewTutorialBlocker"},                                                                                     // 384
		{EventNewTileSwitch, "NewTileSwitch"},                                                                                               // 385
		{EventNewInformationProvider, "NewInformationProvider"},                                                                             // 386
		{EventNewDynamicGuildLogo, "NewDynamicGuildLogo"},                                                                                   // 387
		{EventNewDecoration, "NewDecoration"},                                                                                               // 388
		{EventTutorialUpdate, "TutorialUpdate"},                                                                                             // 389
		{EventTriggerHintBox, "TriggerHintBox"},                                                                                             // 390
		{EventRandomDungeonPositionInfo, "RandomDungeonPositionInfo"},                                                                       // 391
		{EventNewLootChest, "NewLootChest"},                                                                                                 // 392
		{EventUpdateLootChest, "UpdateLootChest"},                                                                                           // 393
		{EventLootChestOpened, "LootChestOpened"},                                                                                           // 394
		{EventUpdateLootProtectedByMobsWithMinimapDisplay, "UpdateLootProtectedByMobsWithMinimapDisplay"},                                   // 395
		{EventNewShrine, "NewShrine"},                                                                                                       // 396
		{EventUpdateShrine, "UpdateShrine"},                                                                                                 // 397
		{EventUpdateRoom, "UpdateRoom"},                                                                                                     // 398
		{EventNewMobSoul, "NewMobSoul"},                                                                                                     // 399
		{EventNewHellgateShrine, "NewHellgateShrine"},                                                                                       // 400
		{EventUpdateHellgateShrine, "UpdateHellgateShrine"},                                                                                 // 401
		{EventActivateHellgateExit, "ActivateHellgateExit"},                                                                                 // 402
		{EventMutePlayerUpdate, "MutePlayerUpdate"},                                                                                         // 403
		{EventShopTileUpdate, "ShopTileUpdate"},                                                                                             // 404
		{EventShopUpdate, "ShopUpdate"},                                                                                                     // 405
		{EventEasyAntiCheatKick, "EasyAntiCheatKick"},                                                                                       // 406
		{EventBattlEyeServerMessage, "BattlEyeServerMessage"},                                                                               // 407
		{EventUnlockVanityUnlock, "UnlockVanityUnlock"},                                                                                     // 408
		{EventAvatarUnlocked, "AvatarUnlocked"},                                                                                             // 409
		{EventCustomizationChanged, "CustomizationChanged"},                                                                                 // 410
		{EventBaseVaultInfo, "BaseVaultInfo"},                                                                                               // 411
		{EventGuildVaultInfo, "GuildVaultInfo"},                                                                                             // 412
		{EventBankVaultInfo, "BankVaultInfo"},                                                                                               // 413
		{EventRecoveryVaultPlayerInfo, "RecoveryVaultPlayerInfo"},                                                                           // 414
		{EventRecoveryVaultGuildInfo, "RecoveryVaultGuildInfo"},                                                                             // 415
		{EventUpdateWardrobe, "UpdateWardrobe"},                                                                                             // 416
		{EventCastlePhaseChanged, "CastlePhaseChanged"},                                                                                     // 417
		{EventGuildAccountLogEvent, "GuildAccountLogEvent"},                                                                                 // 418
		{EventNewHideoutObject, "NewHideoutObject"},                                                                                         // 419
		{EventNewHideoutManagement, "NewHideoutManagement"},                                                                                 // 420
		{EventNewHideoutExit, "NewHideoutExit"},                                                                                             // 421
		{EventInitHideoutAttackStart, "InitHideoutAttackStart"},                                                                             // 422
		{EventInitHideoutAttackCancel, "InitHideoutAttackCancel"},                                                                           // 423
		{EventInitHideoutAttackFinished, "InitHideoutAttackFinished"},                                                                       // 424
		{EventHideoutManagementUpdate, "HideoutManagementUpdate"},                                                                           // 425
		{EventHideoutUpgradeWithPowerCrystalResult, "HideoutUpgradeWithPowerCrystalResult"},                                                 // 426
		{EventIpChanged, "IpChanged"},                                                                                                       // 427
		{EventSmartClusterQueueUpdateInfo, "SmartClusterQueueUpdateInfo"},                                                                   // 428
		{EventSmartClusterQueueActiveInfo, "SmartClusterQueueActiveInfo"},                                                                   // 429
		{EventSmartClusterQueueKickWarning, "SmartClusterQueueKickWarning"},                                                                 // 430
		{EventSmartClusterQueueInvite, "SmartClusterQueueInvite"},                                                                           // 431
		{EventReceivedGvgSeasonPoints, "ReceivedGvgSeasonPoints"},                                                                           // 432
		{EventTowerPowerPointUpdate, "TowerPowerPointUpdate"},                                                                               // 433
		{EventOpenWorldAttackScheduleStart, "OpenWorldAttackScheduleStart"},                                                                 // 434
		{EventOpenWorldAttackScheduleFinished, "OpenWorldAttackScheduleFinished"},                                                           // 435
		{EventOpenWorldAttackScheduleCancel, "OpenWorldAttackScheduleCancel"},                                                               // 436
		{EventOpenWorldAttackConquerStart, "OpenWorldAttackConquerStart"},                                                                   // 437
		{EventOpenWorldAttackConquerFinished, "OpenWorldAttackConquerFinished"},                                                             // 438
		{EventOpenWorldAttackConquerCancel, "OpenWorldAttackConquerCancel"},                                                                 // 439
		{EventOpenWorldAttackConquerStatus, "OpenWorldAttackConquerStatus"},                                                                 // 440
		{EventOpenWorldAttackStart, "OpenWorldAttackStart"},                                                                                 // 441
		{EventOpenWorldAttackEnd, "OpenWorldAttackEnd"},                                                                                     // 442
		{EventNewRandomResourceBlocker, "NewRandomResourceBlocker"},                                                                         // 443
		{EventNewHomeObject, "NewHomeObject"},                                                                                               // 444
		{EventHideoutObjectUpdate, "HideoutObjectUpdate"},                                                                                   // 445
		{EventUpdateInfamy, "UpdateInfamy"},                                                                                                 // 446
		{EventMinimapPositionMarkers, "MinimapPositionMarkers"},                                                                             // 447
		{EventNewTunnelExit, "NewTunnelExit"},                                                                                               // 448
		{EventCorruptedDungeonUpdate, "CorruptedDungeonUpdate"},                                                                             // 449
		{EventCorruptedDungeonStatus, "CorruptedDungeonStatus"},                                                                             // 450
		{EventCorruptedDungeonInfamy, "CorruptedDungeonInfamy"},                                                                             // 451
		{EventHellgateRestrictedAreaUpdate, "HellgateRestrictedAreaUpdate"},                                                                 // 452
		{EventHellgateInfamy, "HellgateInfamy"},                                                                                             // 453
		{EventHellgateStatus, "HellgateStatus"},                                                                                             // 454
		{EventHellgateStatusUpdate, "HellgateStatusUpdate"},                                                                                 // 455
		{EventHellgateSuspense, "HellgateSuspense"},                                                                                         // 456
		{EventReplaceSpellSlotWithMultiSpell, "ReplaceSpellSlotWithMultiSpell"},                                                             // 457
		{EventNewCorruptedShrine, "NewCorruptedShrine"},                                                                                     // 458
		{EventUpdateCorruptedShrine, "UpdateCorruptedShrine"},                                                                               // 459
		{EventCorruptedShrineUsageStart, "CorruptedShrineUsageStart"},                                                                       // 460
		{EventCorruptedShrineUsageCancel, "CorruptedShrineUsageCancel"},                                                                     // 461
		{EventExitUsed, "ExitUsed"},                                                                                                         // 462
		{EventLinkedToObject, "LinkedToObject"},                                                                                             // 463
		{EventLinkToObjectBroken, "LinkToObjectBroken"},                                                                                     // 464
		{EventEstimatedMarketValueUpdate, "EstimatedMarketValueUpdate"},                                                                     // 465
		{EventStuckCancel, "StuckCancel"},                                                                                                   // 466
		{EventDungonEscapeReady, "DungonEscapeReady"},                                                                                       // 467
		{EventFactionWarfareClusterState, "FactionWarfareClusterState"},                                                                     // 468
		{EventFactionWarfareHasUnclaimedWeeklyReportsEvent, "FactionWarfareHasUnclaimedWeeklyReportsEvent"},                                 // 469
		{EventSimpleFeedback, "SimpleFeedback"},                                                                                             // 470
		{EventSmartClusterQueueSkipClusterError, "SmartClusterQueueSkipClusterError"},                                                       // 471
		{EventXignCodeEvent, "XignCodeEvent"},                                                                                               // 472
		{EventAceTokenEvent, "AceTokenEvent"},                                                                                               // 473
		{EventBatchUseItemStart, "BatchUseItemStart"},                                                                                       // 474
		{EventBatchUseItemEnd, "BatchUseItemEnd"},                                                                                           // 475
		{EventRedZonePlayerNotification, "RedZonePlayerNotification"},                                                                       // 476
		{EventRedZoneEventCheatCleanup, "RedZoneEventCheatCleanup"},                                                                         // 477
		{EventRedZoneFortressEventChestOpened, "RedZoneFortressEventChestOpened"},                                                           // 478
		{EventRedZoneWorldEvent, "RedZoneWorldEvent"},                                                                                       // 479
		{EventFactionWarfareStats, "FactionWarfareStats"},                                                                                   // 480
		{EventUpdateFactionBalanceFactors, "UpdateFactionBalanceFactors"},                                                                   // 481
		{EventFactionEnlistmentChanged, "FactionEnlistmentChanged"},                                                                         // 482
		{EventUpdateFactionRank, "UpdateFactionRank"},                                                                                       // 483
		{EventFactionWarfareCampaignRewardsUnlocked, "FactionWarfareCampaignRewardsUnlocked"},                                               // 484
		{EventFeaturedFeatureUpdate, "FeaturedFeatureUpdate"},                                                                               // 485
		{EventNewPowerCrystalObject, "NewPowerCrystalObject"},                                                                               // 486
		{EventMinimapCrystalPositionMarker, "MinimapCrystalPositionMarker"},                                                                 // 487
		{EventCarryPowerCrystalUpdate, "CarryPowerCrystalUpdate"},                                                                           // 488
		{EventPickupPowerCrystalStart, "PickupPowerCrystalStart"},                                                                           // 489
		{EventPickupPowerCrystalCancel, "PickupPowerCrystalCancel"},                                                                         // 490
		{EventPickupPowerCrystalFinished, "PickupPowerCrystalFinished"},                                                                     // 491
		{EventDoSimpleActionStart, "DoSimpleActionStart"},                                                                                   // 492
		{EventDoSimpleActionCancel, "DoSimpleActionCancel"},                                                                                 // 493
		{EventDoSimpleActionFinished, "DoSimpleActionFinished"},                                                                             // 494
		{EventNotifyGuestAccountVerified, "NotifyGuestAccountVerified"},                                                                     // 495
		{EventMightAndFavorReceivedEvent, "MightAndFavorReceivedEvent"},                                                                     // 496
		{EventWeeklyPvpChallengeRewardStateUpdate, "WeeklyPvpChallengeRewardStateUpdate"},                                                   // 497
		{EventNewUnlockedPvpSeasonChallengeRewards, "NewUnlockedPvpSeasonChallengeRewards"},                                                 // 498
		{EventStaticDungeonEntrancesDungeonEventStatusUpdates, "StaticDungeonEntrancesDungeonEventStatusUpdates"},                           // 499
		{EventStaticDungeonDungeonValueUpdate, "StaticDungeonDungeonValueUpdate"},                                                           // 500
		{EventStaticDungeonEntranceDungeonEventsAborted, "StaticDungeonEntranceDungeonEventsAborted"},                                       // 501
		{EventInAppPurchaseConfirmedGooglePlay, "InAppPurchaseConfirmedGooglePlay"},                                                         // 502
		{EventFeatureSwitchInfo, "FeatureSwitchInfo"},                                                                                       // 503
		{EventPartyJoinRequestAborted, "PartyJoinRequestAborted"},                                                                           // 504
		{EventPartyInviteAborted, "PartyInviteAborted"},                                                                                     // 505
		{EventPartyStartHuntRequest, "PartyStartHuntRequest"},                                                                               // 506
		{EventPartyStartHuntRequested, "PartyStartHuntRequested"},                                                                           // 507
		{EventPartyStartHuntRequestAnswer, "PartyStartHuntRequestAnswer"},                                                                   // 508
		{EventPartyPlayerLeaveScheduled, "PartyPlayerLeaveScheduled"},                                                                       // 509
		{EventGuildInviteDeclined, "GuildInviteDeclined"},                                                                                   // 510
		{EventCancelMultiSpellSlots, "CancelMultiSpellSlots"},                                                                               // 511
		{EventNewVisualEventObject, "NewVisualEventObject"},                                                                                 // 512
		{EventCastleClaimProgress, "CastleClaimProgress"},                                                                                   // 513
		{EventCastleClaimProgressLogo, "CastleClaimProgressLogo"},                                                                           // 514
		{EventTownPortalUpdateState, "TownPortalUpdateState"},                                                                               // 515
		{EventTownPortalFailed, "TownPortalFailed"},                                                                                         // 516
		{EventConsumableVanityChargesAdded, "ConsumableVanityChargesAdded"},                                                                 // 517
		{EventFestivitiesUpdate, "FestivitiesUpdate"},                                                                                       // 518
		{EventNewBannerObject, "NewBannerObject"},                                                                                           // 519
		{EventNewMistsImmediateReturnExit, "NewMistsImmediateReturnExit"},                                                                   // 520
		{EventMistsPlayerJoinedInfo, "MistsPlayerJoinedInfo"},                                                                               // 521
		{EventNewMistsStaticEntrance, "NewMistsStaticEntrance"},                                                                             // 522
		{EventNewMistsOpenWorldExit, "NewMistsOpenWorldExit"},                                                                               // 523
		{EventNewTunnelExitTemp, "NewTunnelExitTemp"},                                                                                       // 524
		{EventNewMistsWispSpawn, "NewMistsWispSpawn"},                                                                                       // 525
		{EventMistsWispSpawnStateChange, "MistsWispSpawnStateChange"},                                                                       // 526
		{EventNewMistsCityEntrance, "NewMistsCityEntrance"},                                                                                 // 527
		{EventNewMistsCityRoadsEntrance, "NewMistsCityRoadsEntrance"},                                                                       // 528
		{EventMistsCityRoadsEntrancePartyStateUpdate, "MistsCityRoadsEntrancePartyStateUpdate"},                                             // 529
		{EventMistsCityRoadsEntranceClearStateForParty, "MistsCityRoadsEntranceClearStateForParty"},                                         // 530
		{EventMistsEntranceDataChanged, "MistsEntranceDataChanged"},                                                                         // 531
		{EventNewCagedObject, "NewCagedObject"},                                                                                             // 532
		{EventCagedObjectStateUpdated, "CagedObjectStateUpdated"},                                                                           // 533
		{EventEntrancePartyBindingCreated, "EntrancePartyBindingCreated"},                                                                   // 534
		{EventEntrancePartyBindingCleared, "EntrancePartyBindingCleared"},                                                                   // 535
		{EventEntrancePartyBindingInfos, "EntrancePartyBindingInfos"},                                                                       // 536
		{EventNewMistsBorderExit, "NewMistsBorderExit"},                                                                                     // 537
		{EventNewMistsDungeonExit, "NewMistsDungeonExit"},                                                                                   // 538
		{EventLocalQuestInfos, "LocalQuestInfos"},                                                                                           // 539
		{EventLocalQuestStarted, "LocalQuestStarted"},                                                                                       // 540
		{EventLocalQuestActive, "LocalQuestActive"},                                                                                         // 541
		{EventLocalQuestInactive, "LocalQuestInactive"},                                                                                     // 542
		{EventLocalQuestProgressUpdate, "LocalQuestProgressUpdate"},                                                                         // 543
		{EventNewUnrestrictedPvpZone, "NewUnrestrictedPvpZone"},                                                                             // 544
		{EventTemporaryFlaggingStatusUpdate, "TemporaryFlaggingStatusUpdate"},                                                               // 545
		{EventSpellTestPerformanceUpdate, "SpellTestPerformanceUpdate"},                                                                     // 546
		{EventTransformation, "Transformation"},                                                                                             // 547
		{EventTransformationEnd, "TransformationEnd"},                                                                                       // 548
		{EventUpdateTrustlevel, "UpdateTrustlevel"},                                                                                         // 549
		{EventRevealHiddenTimeStamps, "RevealHiddenTimeStamps"},                                                                             // 550
		{EventModifyItemTraitFinished, "ModifyItemTraitFinished"},                                                                           // 551
		{EventRerollItemTraitValueFinished, "RerollItemTraitValueFinished"},                                                                 // 552
		{EventHuntQuestProgressInfo, "HuntQuestProgressInfo"},                                                                               // 553
		{EventHuntStarted, "HuntStarted"},                                                                                                   // 554
		{EventHuntFinished, "HuntFinished"},                                                                                                 // 555
		{EventHuntAborted, "HuntAborted"},                                                                                                   // 556
		{EventHuntMissionStepStateUpdate, "HuntMissionStepStateUpdate"},                                                                     // 557
		{EventNewHuntTrack, "NewHuntTrack"},                                                                                                 // 558
		{EventHuntMissionUpdate, "HuntMissionUpdate"},                                                                                       // 559
		{EventHuntQuestMissionProgressUpdate, "HuntQuestMissionProgressUpdate"},                                                             // 560
		{EventHuntTrackUsed, "HuntTrackUsed"},                                                                                               // 561
		{EventHuntTrackUseableAgain, "HuntTrackUseableAgain"},                                                                               // 562
		{EventMinimapHuntTrackMarkers, "MinimapHuntTrackMarkers"},                                                                           // 563
		{EventNoTracksFound, "NoTracksFound"},                                                                                               // 564
		{EventHuntQuestAborted, "HuntQuestAborted"},                                                                                         // 565
		{EventInteractWithTrackStart, "InteractWithTrackStart"},                                                                             // 566
		{EventInteractWithTrackCancel, "InteractWithTrackCancel"},                                                                           // 567
		{EventInteractWithTrackFinished, "InteractWithTrackFinished"},                                                                       // 568
		{EventNewDynamicCompound, "NewDynamicCompound"},                                                                                     // 569
		{EventNewDynamicTileComposition, "NewDynamicTileComposition"},                                                                       // 570
		{EventDestroyDynamicTileComposition, "DestroyDynamicTileComposition"},                                                               // 571
		{EventLegendaryItemDestroyed, "LegendaryItemDestroyed"},                                                                             // 572
		{EventAttunementInfo, "AttunementInfo"},                                                                                             // 573
		{EventTerritoryClaimRaidedRawEnergyCrystalResult, "TerritoryClaimRaidedRawEnergyCrystalResult"},                                     // 574
		{EventCarriedObjectExpiryWarning, "CarriedObjectExpiryWarning"},                                                                     // 575
		{EventCarriedObjectExpired, "CarriedObjectExpired"},                                                                                 // 576
		{EventTerritoryRaidStart, "TerritoryRaidStart"},                                                                                     // 577
		{EventTerritoryRaidCancel, "TerritoryRaidCancel"},                                                                                   // 578
		{EventTerritoryRaidFinished, "TerritoryRaidFinished"},                                                                               // 579
		{EventTerritoryRaidResult, "TerritoryRaidResult"},                                                                                   // 580
		{EventTerritoryMonolithActiveRaidStatus, "TerritoryMonolithActiveRaidStatus"},                                                       // 581
		{EventTerritoryMonolithActiveRaidCancelled, "TerritoryMonolithActiveRaidCancelled"},                                                 // 582
		{EventMonolithEnergyStorageUpdate, "MonolithEnergyStorageUpdate"},                                                                   // 583
		{EventMonolithNextScheduledOpenWorldAttackUpdate, "MonolithNextScheduledOpenWorldAttackUpdate"},                                     // 584
		{EventMonolithProtectedBuildingsDamageReductionUpdate, "MonolithProtectedBuildingsDamageReductionUpdate"},                           // 585
		{EventNewBuildingBaseEvent, "NewBuildingBaseEvent"},                                                                                 // 586
		{EventNewFortificationBuilding, "NewFortificationBuilding"},                                                                         // 587
		{EventNewCastleGateBuilding, "NewCastleGateBuilding"},                                                                               // 588
		{EventBuildingDurabilityUpdate, "BuildingDurabilityUpdate"},                                                                         // 589
		{EventMonolithFortificationPointsUpdate, "MonolithFortificationPointsUpdate"},                                                       // 590
		{EventFortificationBuildingUpgradeInfo, "FortificationBuildingUpgradeInfo"},                                                         // 591
		{EventFortificationBuildingsDamageStateUpdate, "FortificationBuildingsDamageStateUpdate"},                                           // 592
		{EventSiegeNotificationEvent, "SiegeNotificationEvent"},                                                                             // 593
		{EventUpdateEnemyWarBannerActive, "UpdateEnemyWarBannerActive"},                                                                     // 594
		{EventTerritoryAnnouncePlayerEjection, "TerritoryAnnouncePlayerEjection"},                                                           // 595
		{EventCastleGateSwitchUseStarted, "CastleGateSwitchUseStarted"},                                                                     // 596
		{EventCastleGateSwitchUseFinished, "CastleGateSwitchUseFinished"},                                                                   // 597
		{EventFortificationBuildingWillDowngrade, "FortificationBuildingWillDowngrade"},                                                     // 598
		{EventBotCommand, "BotCommand"},                                                                                                     // 599
		{EventJournalAchievementProgressUpdate, "JournalAchievementProgressUpdate"},                                                         // 600
		{EventJournalClaimableRewardUpdate, "JournalClaimableRewardUpdate"},                                                                 // 601
		{EventKeySync, "KeySync"},                                                                                                           // 602
		{EventLocalQuestAreaGone, "LocalQuestAreaGone"},                                                                                     // 603
		{EventDynamicTemplate, "DynamicTemplate"},                                                                                           // 604
		{EventDynamicTemplateForcedStateChange, "DynamicTemplateForcedStateChange"},                                                         // 605
		{EventNewOutlandsTeleportationPortal, "NewOutlandsTeleportationPortal"},                                                             // 606
		{EventNewOutlandsTeleportationReturnPortal, "NewOutlandsTeleportationReturnPortal"},                                                 // 607
		{EventOutlandsTeleportationBindingCleared, "OutlandsTeleportationBindingCleared"},                                                   // 608
		{EventOutlandsTeleportationReturnPortalUpdateEvent, "OutlandsTeleportationReturnPortalUpdateEvent"},                                 // 609
		{EventPlayerUsedOutlandsTeleportationPortal, "PlayerUsedOutlandsTeleportationPortal"},                                               // 610
		{EventEncumberedRestricted, "EncumberedRestricted"},                                                                                 // 611
		{EventNewPiledObject, "NewPiledObject"},                                                                                             // 612
		{EventPiledObjectStateChanged, "PiledObjectStateChanged"},                                                                           // 613
		{EventNewSmugglerCrateDeliveryStation, "NewSmugglerCrateDeliveryStation"},                                                           // 614
		{EventKillRewardedNoFame, "KillRewardedNoFame"},                                                                                     // 615
		{EventPickupFromPiledObjectStart, "PickupFromPiledObjectStart"},                                                                     // 616
		{EventPickupFromPiledObjectCancel, "PickupFromPiledObjectCancel"},                                                                   // 617
		{EventPickupFromPiledObjectReset, "PickupFromPiledObjectReset"},                                                                     // 618
		{EventPickupFromPiledObjectFinished, "PickupFromPiledObjectFinished"},                                                               // 619
		{EventArmoryActivityChange, "ArmoryActivityChange"},                                                                                 // 620
		{EventNewKillTrophyFurnitureBuilding, "NewKillTrophyFurnitureBuilding"},                                                             // 621
		{EventHellDungeonsPlayerJoinedInfo, "HellDungeonsPlayerJoinedInfo"},                                                                 // 622
		{EventNewTileSwitchTrigger, "NewTileSwitchTrigger"},                                                                                 // 623
		{EventNewMultiRewardObject, "NewMultiRewardObject"},                                                                                 // 624
		{EventNewHellDungeonSoulShrineObject, "NewHellDungeonSoulShrineObject"},                                                             // 625
		{EventHellDungeonSoulShrineStateUpdate, "HellDungeonSoulShrineStateUpdate"},                                                         // 626
		{EventNewResurrectionShrine, "NewResurrectionShrine"},                                                                               // 627
		{EventUpdateResurrectionShrine, "UpdateResurrectionShrine"},                                                                         // 628
		{EventStandTimeFinished, "StandTimeFinished"},                                                                                       // 629
		{EventEpicAchievementAndStatsUpdate, "EpicAchievementAndStatsUpdate"},                                                               // 630
		{EventSpectateTargetAfterDeathUpdate, "SpectateTargetAfterDeathUpdate"},                                                             // 631
		{EventSpectateTargetAfterDeathEnded, "SpectateTargetAfterDeathEnded"},                                                               // 632
		{EventNewHellDungeonUpwardExit, "NewHellDungeonUpwardExit"},                                                                         // 633
		{EventNewHellDungeonSoulExit, "NewHellDungeonSoulExit"},                                                                             // 634
		{EventNewHellDungeonDownwardExit, "NewHellDungeonDownwardExit"},                                                                     // 635
		{EventNewHellDungeonChestExit, "NewHellDungeonChestExit"},                                                                           // 636
		{EventNewCorruptedStaticEntrance, "NewCorruptedStaticEntrance"},                                                                     // 637
		{EventNewHellDungeonStaticEntrance, "NewHellDungeonStaticEntrance"},                                                                 // 638
		{EventUpdateHellDungeonStaticEntranceState, "UpdateHellDungeonStaticEntranceState"},                                                 // 639
		{EventDebugTriggerHellDungeonShutdownStart, "DebugTriggerHellDungeonShutdownStart"},                                                 // 640
		{EventFullJournalQuestInfo, "FullJournalQuestInfo"},                                                                                 // 641
		{EventJournalQuestProgressInfo, "JournalQuestProgressInfo"},                                                                         // 642
		{EventNewHellDungeonRoomShrineObject, "NewHellDungeonRoomShrineObject"},                                                             // 643
		{EventHellDungeonRoomShrineStateUpdate, "HellDungeonRoomShrineStateUpdate"},                                                         // 644
		{EventSimpleBehaviourBuildingStateUpdate, "SimpleBehaviourBuildingStateUpdate"},                                                     // 645
		{EventSetTimeScaling, "SetTimeScaling"},                                                                                             // 646
		{EventStopTimeScaling, "StopTimeScaling"},                                                                                           // 647
		{EventKeyValidation, "KeyValidation"},                                                                                               // 648
		{EventPlayerJoinMapMarkerTimerStates, "PlayerJoinMapMarkerTimerStates"},                                                             // 649
		{EventNewMapMarkerTimer, "NewMapMarkerTimer"},                                                                                       // 650
		{EventRemoveMapMarkerTimer, "RemoveMapMarkerTimer"},                                                                                 // 651
		{EventNewFactionFortressObject, "NewFactionFortressObject"},                                                                         // 652
		{EventFactionFortressAnnouncePlayerEjection, "FactionFortressAnnouncePlayerEjection"},                                               // 653
		{EventRewardFactionWarfareSupply, "RewardFactionWarfareSupply"},                                                                     // 654
		{EventFactionCaptureAreaProgressUpdate, "FactionCaptureAreaProgressUpdate"},                                                         // 655
		{EventFactionFortressClaimed, "FactionFortressClaimed"},                                                                             // 656
		{EventFactionFortressWeaponCachesSpawned, "FactionFortressWeaponCachesSpawned"},                                                     // 657
		{EventFactionFortressWeaponCacheClaimed, "FactionFortressWeaponCacheClaimed"},                                                       // 658
		{EventFactionFortressFightStateUpdate, "FactionFortressFightStateUpdate"},                                                           // 659
		{EventFactionFortressCutoffFightStateUpdate, "FactionFortressCutoffFightStateUpdate"},                                               // 660
		{EventFactionFortressFightEnded, "FactionFortressFightEnded"},                                                                       // 661
		{EventNewFactionWarfarePortal, "NewFactionWarfarePortal"},                                                                           // 662
		{EventFactionPortalTargetUpdate, "FactionPortalTargetUpdate"},                                                                       // 663
		{EventFactionFortressFightStartedInRemoteClusterEvent, "FactionFortressFightStartedInRemoteClusterEvent"},                           // 664
		{EventFactionFortressFightFinishedInRemoteClusterEvent, "FactionFortressFightFinishedInRemoteClusterEvent"},                         // 665
		{EventFactionDuchySupplyWarDefensiveVictoryEvent, "FactionDuchySupplyWarDefensiveVictoryEvent"},                                     // 666
		{EventFactionDuchyReconnectedFromCutoffEvent, "FactionDuchyReconnectedFromCutoffEvent"},                                             // 667
		{EventFactionFortressCutoffFightCancelledByClusterOwnerChangeEvent, "FactionFortressCutoffFightCancelledByClusterOwnerChangeEvent"}, // 668
		{EventFactionDuchyEnteredCutoffStateEvent, "FactionDuchyEnteredCutoffStateEvent"},                                                   // 669
		{EventLeaveProtectionStateUpdate, "LeaveProtectionStateUpdate"},                                                                     // 670
		{EventRedZoneEventStandings, "RedZoneEventStandings"},                                                                               // 671
		{EventNewFactionBattleStandardDeliveryStation, "NewFactionBattleStandardDeliveryStation"},                                           // 672
		{EventNewLoreSnippetObject, "NewLoreSnippetObject"},                                                                                 // 673
		{EventLoreSnippetObjectStateUpdate, "LoreSnippetObjectStateUpdate"},                                                                 // 674
		{EventLoreSnippedClaimed, "LoreSnippedClaimed"},                                                                                     // 675
		{EventLoreSnippetStatesChangedByCheat, "LoreSnippetStatesChangedByCheat"},                                                           // 676
		{EventNewTeleporterNode, "NewTeleporterNode"},                                                                                       // 677
		{EventTeleporterNodeStateChanged, "TeleporterNodeStateChanged"},                                                                     // 678
		{EventTeleporterConnectionsFullStateUpdate, "TeleporterConnectionsFullStateUpdate"},                                                 // 679
		{EventTeleporterConnectionStateChanged, "TeleporterConnectionStateChanged"},                                                         // 680
		{EventRetrieveCarriableObjectStart, "RetrieveCarriableObjectStart"},                                                                 // 681
		{EventRetrieveCarriableObjectCancel, "RetrieveCarriableObjectCancel"},                                                               // 682
		{EventRetrieveCarriableObjectReset, "RetrieveCarriableObjectReset"},                                                                 // 683
		{EventRetrieveCarriableObjectFinished, "RetrieveCarriableObjectFinished"},                                                           // 684
		{EventLosingCarriableObjectStart, "LosingCarriableObjectStart"},                                                                     // 685
		{EventLosingCarriableObjectFinished, "LosingCarriableObjectFinished"},                                                               // 686
		{EventDragonIncursionClusterState, "DragonIncursionClusterState"},                                                                   // 687
		{EventNotifyPlatformAccountConfirmed, "NotifyPlatformAccountConfirmed"},                                                             // 688
		{EventDragonAreaMainQuestStateUpdateBase, "DragonAreaMainQuestStateUpdateBase"},                                                     // 689
		{EventDragonAreaPlayerJoinedInfo, "DragonAreaPlayerJoinedInfo"},                                                                     // 690
		{EventDragonAreaMainQuestStateUpdate, "DragonAreaMainQuestStateUpdate"},                                                             // 691
		{EventDebugTriggerDragonAreaShutdownStart, "DebugTriggerDragonAreaShutdownStart"},                                                   // 692
		{EventBleedOut, "BleedOut"},                                                                                                         // 693
		{EventNewDragonAreaEntrance, "NewDragonAreaEntrance"},                                                                               // 694
		{EventNewDragonAreaExit, "NewDragonAreaExit"},                                                                                       // 695
		{EventDragonAreaExitStatusUpdate, "DragonAreaExitStatusUpdate"},                                                                     // 696
		{EventUpdateDragonEnergy, "UpdateDragonEnergy"},                                                                                     // 697
		{EventDragonAreaTeleporterKeyUpdate, "DragonAreaTeleporterKeyUpdate"},                                                               // 698
		{EventUsingDragonAreaEntranceStateUpdate, "UsingDragonAreaEntranceStateUpdate"},                                                     // 699
		{EventDragonAreaEntranceBindingStateUpdate, "DragonAreaEntranceBindingStateUpdate"},                                                 // 700
		{EventFactionTraderZoneBuffFailure, "FactionTraderZoneBuffFailure"},                                                                 // 701
		{EventSmartClusterQueueContingentEntered, "SmartClusterQueueContingentEntered"},                                                     // 702
		{EventNewCorpseObject, "NewCorpseObject"},                                                                                           // 703
		{EventClusterSyncedStringValueUpdate, "ClusterSyncedStringValueUpdate"},                                                             // 704
		{EventClusterSyncedBoolValueUpdate, "ClusterSyncedBoolValueUpdate"},                                                                 // 705
		{EventClusterSyncedIntValueUpdate, "ClusterSyncedIntValueUpdate"},                                                                   // 706
		{EventClusterSyncedStringValuesSnapshot, "ClusterSyncedStringValuesSnapshot"},                                                       // 707
		{EventClusterSyncedBoolValuesSnapshot, "ClusterSyncedBoolValuesSnapshot"},                                                           // 708
		{EventClusterSyncedIntValuesSnapshot, "ClusterSyncedIntValuesSnapshot"},                                                             // 709
		{EventFixedRotationForcedMovementPositionUpdate, "FixedRotationForcedMovementPositionUpdate"},                                       // 710
		{EventInventoryFrozenSlotsUpdate, "InventoryFrozenSlotsUpdate"},                                                                     // 711
	}

	expected := int(EventInventoryFrozenSlotsUpdate) + 1
	if len(golden) != expected {
		t.Fatalf("golden list has %d entries, expected %d", len(golden), expected)
	}

	for i, g := range golden {
		if int(g.code) != i {
			t.Errorf("golden[%d]: %s has value %d, expected %d (position drift in const block)",
				i, g.name, int(g.code), i)
		}
		if got := g.code.String(); got != g.name {
			t.Errorf("golden[%d]: String() = %q, expected %q (typo in EventCodeNames map)",
				i, got, g.name)
		}
	}
}

// TestEventCodeNamesCompleteness verifies that every Event* constant in the
// iota block has a corresponding entry in EventCodeNames. This catches
// copy-paste mistakes where a new const is added but the map is not updated.
func TestEventCodeNamesCompleteness(t *testing.T) {
	// Enumerate all EventCode values from EventUnused (0) to the last known
	// constant. Every value in [0, maxCode] should either map to a name or
	// be explicitly absent — but since we use iota with no gaps, every value
	// in range should have a name.
	maxCode := int(EventInventoryFrozenSlotsUpdate)
	if got := len(EventCodeNames); got != maxCode+1 {
		t.Errorf("len(EventCodeNames) = %d, want %d (every iota value 0..%d should have a name)",
			got, maxCode+1, maxCode)
	}

	// Verify no EventCode in range resolves to "Unknown(...)"
	for i := 0; i <= maxCode; i++ {
		name := EventCode(i).String()
		if strings.HasPrefix(name, "Unknown(") {
			t.Errorf("EventCode(%d).String() = %q — missing entry in EventCodeNames", i, name)
		}
	}
}

// TestRedZoneEventClusterStatusRemoved verifies that the removed event code
// is no longer present in the names map (it was deprecated upstream).
func TestRedZoneEventClusterStatusRemoved(t *testing.T) {
	for _, name := range EventCodeNames {
		if name == "RedZoneEventClusterStatus" {
			t.Error("RedZoneEventClusterStatus should have been removed from EventCodeNames")
		}
	}
}

// TestPartyOperationCodes pins the values seen in recordings of the game, since the tests
// of the handlers use the names on both sides.
func TestPartyOperationCodes(t *testing.T) {
	if OperationGetCharacterEquipment != 143 || OperationGetPartyMemberCluster != 546 {
		t.Errorf("codes = %d and %d, want 143 and 546", OperationGetCharacterEquipment, OperationGetPartyMemberCluster)
	}
	if OperationChangeEquipmentSpell != 270 {
		t.Errorf("code = %d, want 270", OperationChangeEquipmentSpell)
	}
	for code, want := range map[EventCode]int{EventPartyFinderUpdate: 371, EventPartyFinderEquipmentSnapshot: 373} {
		if int(code) != want {
			t.Errorf("event = %d, want %d", code, want)
		}
	}
}

func TestSurroundings(t *testing.T) {
	for code, want := range map[EventCode]bool{
		EventNewCharacter: true, EventNewMistsWispSpawn: true, EventMiniMapPing: true, EventMinimapPositionMarkers: true,
		EventMistsWispSpawnStateChange: true, EventLocalTreasuresUpdate: true, EventMistsEntranceDataChanged: true,
		EventFactionPortalTargetUpdate: true, EventHuntTrackUsed: true, EventRemoveMapMarkerTimer: true,
		EventRandomDungeonPositionInfo: true, EventLootChestOpened: true,
		EventLeave: true, EventCharacterEquipmentChanged: true, EventMinimapZergs: true,
		EventMatchNewCombatRound: false, EventCastSpell: false, EventMounted: false, EventSimpleFeedback: false,
	} {
		if got := code.Surroundings(); got != want {
			t.Errorf("%v = %v, want %v", code, got, want)
		}
	}
}
