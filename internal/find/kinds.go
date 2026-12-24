package find

import "strings"

// Sort is a kind of show that somebody may type. Tags are its spellings in the list the catalogue
// is made from, Words what people write besides Label.
type Sort struct {
	Key, Label  string
	Tags, Words []string
}

// Sorts is written by hand: places, activities, genres, and who a show is for. Nothing that tells
// how a story turns or ends may come in here, also not when it is only likely to: no death, no
// loops, no memory, no apocalypse that comes as a surprise. If in doubt, leave it out.
var Sorts = func() []Sort {
	var out []Sort
	for _, l := range strings.Split(strings.TrimSpace(sorts), "\n") {
		f := strings.Split(l, "|")
		k := Sort{Key: f[0], Label: f[1]}
		cut := func(s string) (w []string) {
			for _, t := range strings.Split(s, ",") {
				if t = strings.TrimSpace(t); t != "" {
					w = append(w, t)
				}
			}
			return
		}
		k.Tags, k.Words = cut(f[2]), cut(f[3])
		out = append(out, k)
	}
	return out
}()

// key | label | tags of the list | other words people type
const sorts = `
action|Action|action|
adventure|Adventure|adventure|adventures
comedy|Comedy|comedy|comedies, funny, humor, humour
drama|Drama|drama|dramas
ecchi|Ecchi|ecchi|etchi
fantasy|Fantasy|fantasy|
horror|Horror|horror|scary
mahou shoujo|Magical girls|magical girl, mahou shoujo|magical girl, mahou shoujo, mahou shojo
mecha|Mecha|mecha, super robot, real robot, super robots, real robots, piloted robot|giant robots, giant robot, mech, mechs
music|Music|music|musical, songs
mystery|Mystery|mystery|mysteries
psychological|Psychological|psychological|psychology
romance|Romance|romance|romantic, love story, love stories
sci-fi|Sci-fi|sci-fi, sci fi, science fiction, science-fiction|science fiction, scifi, sf
slice of life|Slice of life|slice of life|sol, everyday life, daily life
sports|Sports|sports|sport
supernatural|Supernatural|supernatural|
thriller|Thriller|thriller, suspense|suspense, thrillers
shounen|Shounen|shounen|shonen
shoujo|Shoujo|shoujo|shojo
seinen|Seinen|seinen|
josei|Josei|josei|
kids|Kids|kids, kodomo|children, for kids, for children, kodomo
family|Family|family friendly, family life|family friendly, families
romantic comedy|Romantic comedy|romantic comedy|romcom, rom com, love comedy
isekai|Isekai|isekai, person in a strange world, summoned into another world|other world, another world, parallel world
villainess|Villainess|villainess|villainesses, otome isekai
harem|Harem|harem, female harem|
reverse harem|Reverse harem|reverse harem, male harem|male harem
girls love|Girls' love|yuri, girls love, girls' love, shoujo-ai, shoujo ai, gl|yuri, gl, shoujo ai, lesbian
boys love|Boys' love|boys' love, boys love, bl, shounen-ai, shounen ai, yaoi, danmei|yaoi, bl, shounen ai, gay, danmei
iyashikei|Iyashikei|iyashikei, iyashi-kei|healing, relaxing, calm, cozy, cosy
cute girls|Cute girls doing cute things|cute girls doing cute things, cgdct|cute girls, cgdct, moe
cute boys|Cute boys doing cute things|cute boys doing cute things|cute boys
parody|Parody|parody|parodies, spoof
satire|Satire|satire|
avant garde|Avant-garde|avant garde, avant-garde, experimental animation|avant garde, experimental
cyberpunk|Cyberpunk|cyberpunk|cyber punk
steampunk|Steampunk|steampunk|steam punk
space opera|Space opera|space opera|space operas
dark fantasy|Dark fantasy|dark fantasy|
high fantasy|High fantasy|high fantasy, epic fantasy|epic fantasy
urban fantasy|Urban fantasy|urban fantasy, contemporary fantasy|contemporary fantasy
historical|Historical|historical|history, period drama
super power|Superpowers|super power, superpowers|super power, superpower, super powers, powers
superhero|Superheroes|superhero, superheroes|superhero, hero, heroes
military|Military|military|army, soldiers
war|War|war|wars
politics|Politics|politics, political|political
philosophy|Philosophy|philosophy|philosophical
educational|Educational|educational|education, learning
cooking|Cooking|cooking, food preparation, gourmet, baking|cook, chef, chefs, food, gourmet, baking, foodie
restaurant|Restaurants|restaurant, restaurants, cafe|restaurant, cafe, cafes, coffee
alcohol|Drinks and bars|bar, sake|bar, bars, sake, bartender, bartending
farming|Farming|agriculture, horticulture|farm, farmer, agriculture, farms, gardening
fishing|Fishing|fishing|fish
camping|Camping and outdoors|outdoor activities, camping|camping, camp, outdoors, hiking, mountain climbing
travel|Travel|travel, tourism|travelling, traveling, road trip, trip
basketball|Basketball|basketball|
football|Football|association football, soccer, football|soccer, footballers
american football|American football|american football|
baseball|Baseball|baseball|
volleyball|Volleyball|volleyball|volley ball, volley
tennis|Tennis|tennis|
table tennis|Table tennis|table tennis|ping pong
badminton|Badminton|badminton|
golf|Golf|golf|golfing
rugby|Rugby|rugby|
swimming|Swimming|swimming|swim, swimmers
cycling|Cycling|cycling, bicycling|bicycle, bicycles, bike, biking
ice skating|Ice skating|ice skating, ice-skating, figure skating, hockey|figure skating, skating, ice hockey
running|Running and athletics|track and field, athletics|track and field, athletics, marathon
boxing|Boxing|boxing|boxer, boxers
wrestling|Wrestling|wrestling|wrestler, pro wrestling, sumo
judo|Judo|judo|
martial arts|Martial arts|martial arts, hand to hand combat|karate, kung fu, kungfu, mma, martial art
archery|Archery|archery|bow, kyudo, archer
fitness|Fitness|fitness|gym, bodybuilding, workout
gymnastics|Gymnastics|gymnastics|gymnast
motorsport|Motorsport|motorsport, racing|racing, race, car racing, formula 1
cars|Cars|cars|car
motorcycles|Motorcycles|motorcycles, mopeds, scooter|motorcycle, motorbike, motorbikes, bikers, biker
trains|Trains|trains|train, railway, railways
aviation|Flying|aviation, air force, air combat|airplanes, planes, pilots, pilot, flying, fighter jets
ships|Ships|ships, shipboard, navy, submarine|ship, navy, submarine, submarines, boats
tanks|Tanks|tanks, tank warfare|tank
guns|Guns|guns, gunfights, girls with guns|gun, shooting, girls with guns
swords|Swords|swordplay, swords & co, sword|sword, swordsman, swordsmen, sword fighting, swordplay
samurai|Samurai|samurai|samurais, shogun, shinsengumi
ninja|Ninja|ninja|ninjas, shinobi
pirates|Pirates|pirates, pirate, space pirates|pirate
knights|Knights|knight|knight
dragons|Dragons|dragons, dragon|dragon
vampires|Vampires|vampire, vampires|vampire
werewolves|Werewolves|werewolf|werewolf
witches|Witches|witch, witches|witch
magic|Magic|magic, spellcasting, magic circles, sorcery|wizard, wizards, mage, mages, sorcery, sorcerer, magician
magic school|Magic schools|magic school|magic academy, magical school
elves|Elves|elf, elves|elf
mermaids|Mermaids|mermaid, mermaids|mermaid
goblins|Goblins|goblin|goblin
monsters|Monsters|monster, monsters|monster, creatures
monster girls|Monster girls|monster girl|monster girl
kaiju|Kaiju|kaiju, daikaijuu|giant monsters, giant monster
demons|Demons|demon, demons, demon king|demon, devil, devils, demon king
youkai|Youkai|youkai|yokai, spirits
ghosts|Ghost stories|ghost stories|ghost story, ghost stories, kaidan
exorcists|Exorcists|exorcism, exorcists|exorcist, exorcism
mythology|Mythology|mythology, japanese mythology, greek mythology, norse mythology, chinese mythology|myths, myth, gods, greek mythology, norse mythology
fairy tales|Fairy tales|fairy tale, based on a fairy tale, folklore|fairy tale, folklore, folk tales
kemonomimi|Animal ears|kemonomimi, nekomimi|cat girls, cat girl, catgirl, catgirls, nekomimi, animal ears, fox girl
animals|Animals|animals, animal protagonists, animal protagonist, primarily animal cast|animal, talking animals
cats|Cats|cats, domestic cat|cat, kitten, kittens
dogs|Dogs|dogs|dog, puppy, puppies
birds|Birds|birds, penguins|bird, penguin, penguins
horses|Horses|horses, horse racing|horse, horse racing
pets|Pets|pets|pet
dinosaurs|Dinosaurs|dinosaurs, dinosaur|dinosaur
robots|Robots|robots, robot, robots & android|robot
space|Space|space, outer space, space travel, space battles, on spaceship|outer space, spaceship, spaceships, astronaut, astronauts, planets
astronomy|Astronomy|astronomy|stars, stargazing
ocean|The sea|ocean, coastal, underwater|sea, ocean, beach, diving, underwater
island|Islands|island|island, okinawa
countryside|Countryside|countryside, rural|rural, village
school|School|school, school life, high school, middle school, elementary school|school life, high school, highschool, middle school, students
school club|School clubs|school club, school clubs, club|school club, club, clubs, after school
student council|Student council|student government, absurdly powerful student council|student government
delinquents|Delinquents|delinquents, delinquent|delinquent, gangs, bad boys, bancho
university|University|university, college|college, uni, campus
teachers|Teachers|teacher, teachers, female teacher|teacher
all girls school|All-girls schools|all-girls school, all girls school|girls school, all girls
office|Office life|office lady, office worker, office, salaryman, workplace, work life, working life|office, office lady, salaryman, workplace, work, coworkers, adults working
idols|Idols|idol, idols, idols (female), idols (male)|idol
band|Bands|band, musical band, rock music|band, rock band, rock, guitar, rock music
classical music|Classical music|classical music|orchestra, piano, violin, classical
dancing|Dancing|dancing|dance, ballet, ballroom
theater|Theatre|theater, musical theater, performing arts, acting|theatre, theater, acting, actors, stage, rakugo
showbiz|Show business|showbiz, entertainment industry|entertainment industry, show business, celebrities
vtubers|VTubers|vtuber, vtubers|vtuber, streamer, streamers, streaming
drawing|Drawing and art|drawing, painting, visual arts|art, arts, painting, artist, artists, drawing
manga artists|Making manga and anime|manga & doujinshi, doujinshi, anime industry, animation industry|mangaka, manga artist, making manga, making anime, anime industry
writing|Writing|writing, writers, literature|writer, writers, novelist, literature, books, library
photography|Photography|photography|photo, camera, photographer
fashion|Fashion|fashion, makeup|clothes, model, models, makeup
cosplay|Cosplay|cosplay, cosplaying|cosplayer
otaku|Otaku culture|otaku, otaku culture|geek, geeks, nerd, nerds, akihabara
video games|Video games|video games, video game|gaming, gamer, gamers, video game, game, games, esports
virtual reality|Virtual worlds|virtual world, virtual reality, mmorpg|vr, mmo, mmorpg, virtual world, virtual reality, game world
rpg|Role-playing games|rpg, game elements|rpg, role playing, leveling, level up
card games|Card games|card games, card battles, card battle, based on a card game|card game, cards, tcg, karuta
board games|Board games|board games, board game, strategy game|board game, shogi, chess, go game
mahjong|Mahjong|mahjong|majong, mah jong
gambling|Gambling|gambling, high stakes games, high stakes game|gamble, casino, poker, betting
detective|Detectives|detective, detectives|detectives, investigation, whodunit, sleuth
police|Police|police, policeman, cops|cop, cops, policeman
crime|Crime|crime, crime fiction, organized crime|criminals, criminal, heist
mafia|Mafia and yakuza|mafia, yakuza|yakuza, gangster, gangsters
assassins|Assassins|assassins, assassin, contract killer / assassin|assassin, hitman, hitmen, killer for hire
spies|Spies|espionage|spy, espionage, secret agent, secret agents
thieves|Thieves|thievery, thieves, thief|thief, phantom thief
bounty hunters|Bounty hunters|bounty hunter, bounty hunters|bounty hunter
adventurers|Adventurers and guilds|guilds, dungeon|guild, guilds, dungeon, dungeons, adventurer
medicine|Medicine|medicine, medical, healthcare and medicine, hospital, medic, doctors, nurse|medical, doctor, doctors, hospital, nurse
science|Science|science, food science, technology|scientist, scientists, chemistry, physics
law|Law|law, lawyers|lawyer, lawyers, court
business|Business|economics|economics, economy, trade, merchant, merchants
alchemy|Alchemy|alchemy|alchemist, alchemists
maids|Maids|maids, maid|maid
butlers|Butlers|butler|butler
nobility|Nobility and courts|nobility, royalty, aristocracy, nobleman, royal affairs, court politics|royalty, royal, princess, prince, palace, aristocrats, noble, nobles
kingdom building|Kingdom building|kingdom management|kingdom, kingdom management, territory
medieval|Medieval|medieval, middle ages|middle ages, castle, castles
feudal japan|Feudal Japan|feudal japan, sengoku period, edo period, heian period|sengoku, edo, edo period, heian
meiji era|Meiji era|meiji era, bakumatsu - meiji period|meiji, bakumatsu, taisho
ancient china|Ancient China|ancient china, romance of the three kingdoms|three kingdoms, imperial china
wuxia|Wuxia|wuxia, xianxia, cultivation|xianxia, cultivation, xuanhuan
chinese animation|Chinese animation|chinese animation|donghua, chinese, chinese anime
korean animation|Korean animation|korean animation|korean, aeni
world war ii|World War II|world war ii, world war 2|ww2, wwii, world war 2, second world war
western|Westerns|western|wild west, cowboy, cowboys
childcare|Raising children|childcare, parenting, parenthood|childcare, parenting, raising a child, babysitting, single father, single dad
marriage|Marriage|marriage|married, married couple, married life, husband and wife
gyaru|Gyaru|gyaru|gal
chuunibyou|Chuunibyou|chuunibyou|chunibyo, chuuni
crossdressing|Crossdressing|crossdressing, cross-dressing|cross dressing
christmas|Christmas|christmas|xmas
tokusatsu|Tokusatsu|tokusatsu, sentai|sentai
stop motion|Stop motion|stop motion, stop motion animation, puppetry|claymation, puppets
cg|3D animation|full cgi|3d, cgi, cg, full cgi
no dialogue|Without words|no dialogue|silent, no dialogue
short|Short episodes|short episodes, half-length episodes|short episodes, short anime
anthology|Anthologies|anthology|anthology
light novel|From a light novel|based on a light novel|light novel, light novels, ln
visual novel|From a visual novel|based on a visual novel, based on an eroge, based on an otome game|visual novel, visual novels, vn, otome game, otome
game adaptation|From a game|based on a video game, based on a mobile game|game adaptation, based on a game, video game adaptation
webtoon|From a webtoon|based on a webtoon, manhua|webtoon, manhwa, manhua
4-koma|From a four-panel manga|based on a 4-koma manga|4 koma, 4koma, yonkoma
`
