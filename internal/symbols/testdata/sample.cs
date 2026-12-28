using System;
using Alias = System.String;

namespace Shop.Orders
{
    public delegate int Rate(int input);

    [Serializable]
    public class Order<T> : Base, IOrder
    {
        public const int Limit = 10;
        private int price, count;
        public event EventHandler Changed;
        public int Total { get; set; }

        public Order(int price) { this.price = price; }

        public int Sum(int rate, out int rest)
        {
            var sum = price * rate + Limit;
            foreach (var item in items) { sum += item.Value; }
            Func<int, int> op = x => x + 1;
            int Inner(int y) { return y; }
            try { Inner(sum); } catch (Exception err) { throw err; }
            if (sum is int narrowed) { rest = narrowed; }
            return this.count;
        }
    }

    public interface IOrder { int Sum(int rate, out int rest); }
    public struct Point { public int X; }
    public enum Color { Red, Green }
    public record Person(string Name);
}
