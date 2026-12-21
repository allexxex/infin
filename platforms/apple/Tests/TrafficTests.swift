import Foundation

@main
enum TrafficTests {
    static func main() {
        func sample(_ text: String, _ t: Double) -> TrafficSnapshot? {
            TrafficSnapshot(Data(text.utf8), time: t)
        }
        let first = sample("1,100,200,7", 1)!
        let next = sample("1,300,1200,2", 3)!
        precondition(next.connections == 2 && next.upload == 300 && next.download == 1200)
        precondition(next.rates(since: first)?.download == 500)
        precondition(next.rates(since: first)?.upload == 100)
        precondition(first.rates(since: nil) == nil)
        precondition(first.rates(since: first) == nil)
        precondition(sample("2,300,1200,5", 4)!.rates(since: first) == nil)
        precondition(sample("1,3,1200,5", 4)!.rates(since: first) == nil)
        precondition(sample("1,100,200,0", 4)!.rates(since: first)?.download == 0)
        precondition(sample("1,300,400,5", 10)!.rates(since: first) == nil)
        for bad in ["", "3,,1,2", "a,1,2,3", "1,2,3,-4", "1,2,3,4,5", "0,0,0,0", "1,2,3,4\n",
                    "1,99999999999999999999,0,0", String(repeating: "0", count: 99)] {
            precondition(sample(bad, 2) == nil)
        }
        precondition(TrafficSnapshot.bytes(1024) == "1.0 KB")
        precondition(TrafficSnapshot.bytes(0) == "0 B")
        print("Traffic snapshot, session changes, resets and unavailable data passed")
    }
}
