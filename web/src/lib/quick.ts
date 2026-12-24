/** The lists that Browse offers at once, by what they set in its address. */
const season = (add: number) => {
  const n = new Date().getFullYear() * 4 + Math.floor(new Date().getMonth() / 3) + add;
  return { season: ["WINTER", "SPRING", "SUMMER", "FALL"][n % 4]!, year: String(Math.floor(n / 4)), sort: "popular" };
};
export const QUICK: [name: string, want: Record<string, string>, words: string][] = [
  ["Trending", {}, "trending anime, popular now, what is hot, what to watch"],
  ["This season", season(0), "new anime, airing now, currently airing, latest anime, recent anime, seasonal"],
  ["Next season", season(1), "upcoming anime, coming soon, announced, future"],
  ["Top rated", { sort: "score" }, "best anime, top anime, good anime, highest rated, best rated, masterpieces, recommended"],
  ["Films", { format: "MOVIE", sort: "popular" }, "anime films, movies, anime movies, cinema"],
  ["All", { sort: "popular" }, "all anime, most popular, popular anime, every anime"],
];
