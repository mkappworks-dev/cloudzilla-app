#include <string>
namespace shop {

using Id = int;

template <typename T>
class Order : public Base {
public:
    Order(int price) : price_(price) {}
    ~Order();
    int total(int rate) const;
    static int limit;
    T &item() { return item_; }
    bool operator==(const Order &other) const;
private:
    int price_;
    T item_;
};

enum class Color { Red, Green };

struct Point { int x, y; };

constexpr int kLimit = 10;

template <typename T>
int Order<T>::total(int rate) const
{
    auto sum = price_ * rate + kLimit;
    for (auto &entry : entries) { sum += entry; }
    auto op = [&sum](int x) { return x + sum; };
    try { op(1); } catch (const Error &err) { throw; }
    return shop::helper(sum);
}

int helper(int value) { return value; }
}
