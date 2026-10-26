#!/usr/bin/env python3
"""Generates the seed migrations for catalog, inventory and fulfilment.

One source of truth for product and store IDs, so the seeds of different
services always agree. Each service still loads only its own data into its own
database. Run after editing the lists below:

    python scripts/gen_seed.py

Brands are fictional.
"""

from __future__ import annotations

import hashlib
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

STORES = [
    # id, name, address, lat, lng, radius_m
    ("blr-indiranagar", "Indiranagar", "12th Main, HAL 2nd Stage, Indiranagar", 12.9719, 77.6412, 3000),
    ("blr-koramangala", "Koramangala", "80 Feet Rd, 4th Block, Koramangala", 12.9352, 77.6245, 3000),
    ("blr-hsr", "HSR Layout", "27th Main, Sector 1, HSR Layout", 12.9116, 77.6474, 3000),
    ("blr-jayanagar", "Jayanagar", "11th Main, 4th Block, Jayanagar", 12.9250, 77.5938, 3000),
]

RIDER_NAMES = [
    "Arjun", "Kiran", "Manjunath", "Ravi", "Suresh", "Imran", "Pradeep", "Naveen",
    "Lokesh", "Farhan", "Venkatesh", "Deepak", "Harish", "Salman", "Girish", "Mohan",
]

# category id, name, emoji, list of (name, brand, unit, price ₹, mrp ₹, emoji)
CATALOG = [
    ("fruits-vegetables", "Fruits & Vegetables", "🥦", [
        ("Robusta Banana", "Lalbagh Fresh", "1 kg", 59, 70, "🍌"),
        ("Shimla Apple", "Lalbagh Fresh", "4 pcs", 149, 180, "🍎"),
        ("Nagpur Orange", "Lalbagh Fresh", "1 kg", 99, 120, "🍊"),
        ("Alphonso Mango", "Malnad Orchards", "2 pcs", 189, 220, "🥭"),
        ("Green Grapes", "Malnad Orchards", "500 g", 79, 95, "🍇"),
        ("Hybrid Tomato", "Lalbagh Fresh", "1 kg", 39, 49, "🍅"),
        ("Onion", "Lalbagh Fresh", "1 kg", 45, 55, "🧅"),
        ("Potato", "Lalbagh Fresh", "1 kg", 35, 45, "🥔"),
        ("Carrot (Ooty)", "Nilgiri Greens", "500 g", 32, 40, "🥕"),
        ("Broccoli", "Nilgiri Greens", "1 pc", 69, 85, "🥦"),
        ("Cucumber", "Lalbagh Fresh", "500 g", 25, 30, "🥒"),
        ("Coriander Leaves", "Nilgiri Greens", "100 g", 15, 20, "🌿"),
        ("Tender Coconut", "Malnad Orchards", "1 pc", 55, 65, "🥥"),
    ]),
    ("dairy-bread-eggs", "Dairy, Bread & Eggs", "🥛", [
        ("Toned Milk", "Kaveri Dairy", "500 ml", 27, 27, "🥛"),
        ("Full Cream Milk", "Kaveri Dairy", "1 L", 66, 66, "🥛"),
        ("Fresh Curd", "Kaveri Dairy", "400 g", 35, 38, "🥣"),
        ("Salted Butter", "Kaveri Dairy", "100 g", 58, 60, "🧈"),
        ("Paneer", "Kaveri Dairy", "200 g", 89, 95, "🧀"),
        ("Cheese Slices", "Nandi Farms", "10 slices", 145, 160, "🧀"),
        ("Brown Eggs", "Nandi Farms", "6 pcs", 62, 70, "🥚"),
        ("White Eggs", "Nandi Farms", "12 pcs", 89, 99, "🥚"),
        ("Whole Wheat Bread", "Basavanagudi Bakes", "400 g", 45, 50, "🍞"),
        ("Milk Bread", "Basavanagudi Bakes", "350 g", 38, 40, "🍞"),
        ("Greek Yogurt", "Nandi Farms", "100 g", 49, 55, "🥣"),
        ("Buttermilk", "Kaveri Dairy", "200 ml", 15, 15, "🥛"),
        ("Ghee", "Kaveri Dairy", "500 ml", 329, 360, "🫙"),
    ]),
    ("snacks-munchies", "Snacks & Munchies", "🍿", [
        ("Salted Potato Chips", "Crunchwala", "52 g", 20, 20, "🥔"),
        ("Masala Potato Chips", "Crunchwala", "52 g", 20, 20, "🌶️"),
        ("Banana Chips", "Malabar Snacks", "200 g", 85, 99, "🍌"),
        ("Mixture Namkeen", "Malabar Snacks", "400 g", 99, 115, "🥜"),
        ("Roasted Peanuts", "Malabar Snacks", "200 g", 55, 65, "🥜"),
        ("Butter Popcorn", "Crunchwala", "90 g", 45, 50, "🍿"),
        ("Nacho Chips", "Crunchwala", "150 g", 79, 90, "🌮"),
        ("Khakhra Methi", "Malabar Snacks", "200 g", 75, 85, "🫓"),
        ("Bhujia Sev", "Malabar Snacks", "400 g", 105, 120, "🥨"),
        ("Makhana Peri Peri", "Crunchwala", "75 g", 99, 120, "⚪"),
        ("Pretzels", "Crunchwala", "100 g", 65, 75, "🥨"),
        ("Trail Mix", "Nandi Farms", "150 g", 149, 175, "🥜"),
    ]),
    ("cold-drinks-juices", "Cold Drinks & Juices", "🧃", [
        ("Cola", "Fizzwell", "750 ml", 40, 40, "🥤"),
        ("Lemon Soda", "Fizzwell", "750 ml", 40, 40, "🍋"),
        ("Orange Fizz", "Fizzwell", "750 ml", 40, 40, "🍊"),
        ("Mango Drink", "Sunpatch", "1.2 L", 70, 75, "🥭"),
        ("Mixed Fruit Juice", "Sunpatch", "1 L", 110, 125, "🧃"),
        ("Coconut Water", "Malnad Orchards", "200 ml", 45, 50, "🥥"),
        ("Cold Coffee", "Brewline", "180 ml", 60, 65, "☕"),
        ("Iced Tea Peach", "Brewline", "350 ml", 50, 55, "🍑"),
        ("Packaged Water", "Kaveri Springs", "1 L", 20, 20, "💧"),
        ("Energy Drink", "Fizzwell", "250 ml", 110, 125, "⚡"),
        ("Jaljeera", "Sunpatch", "250 ml", 25, 30, "🫗"),
        ("Rose Milk", "Kaveri Dairy", "200 ml", 30, 30, "🌹"),
    ]),
    ("breakfast-instant", "Breakfast & Instant Food", "🥣", [
        ("Corn Flakes", "Morning Mill", "475 g", 189, 210, "🥣"),
        ("Rolled Oats", "Morning Mill", "1 kg", 199, 230, "🌾"),
        ("Muesli Fruit & Nut", "Morning Mill", "500 g", 299, 340, "🥣"),
        ("Masala Instant Noodles", "Zipnoodle", "4 x 70 g", 56, 60, "🍜"),
        ("Hakka Noodles", "Zipnoodle", "600 g", 99, 110, "🍜"),
        ("Rava Idli Mix", "Udupi Kitchen", "500 g", 89, 99, "🍚"),
        ("Dosa Batter", "Udupi Kitchen", "1 kg", 75, 80, "🥞"),
        ("Upma Mix", "Udupi Kitchen", "200 g", 55, 60, "🍲"),
        ("Peanut Butter Crunchy", "Nandi Farms", "350 g", 179, 210, "🥜"),
        ("Mixed Fruit Jam", "Sunpatch", "500 g", 145, 160, "🍓"),
        ("Pasta Penne", "Zipnoodle", "500 g", 89, 99, "🍝"),
        ("Ready Poha", "Udupi Kitchen", "80 g", 35, 40, "🍛"),
        ("Honey", "Malnad Orchards", "250 g", 145, 165, "🍯"),
    ]),
    ("atta-rice-dal", "Atta, Rice & Dal", "🌾", [
        ("Whole Wheat Atta", "Annapoorna Mills", "5 kg", 249, 290, "🌾"),
        ("Sona Masoori Rice", "Annapoorna Mills", "5 kg", 389, 450, "🍚"),
        ("Basmati Rice", "Annapoorna Mills", "1 kg", 159, 189, "🍚"),
        ("Toor Dal", "Annapoorna Mills", "1 kg", 169, 189, "🫘"),
        ("Moong Dal", "Annapoorna Mills", "500 g", 89, 99, "🫘"),
        ("Chana Dal", "Annapoorna Mills", "1 kg", 109, 125, "🫘"),
        ("Rajma", "Annapoorna Mills", "500 g", 99, 115, "🫘"),
        ("Ragi Flour", "Annapoorna Mills", "1 kg", 75, 85, "🌾"),
        ("Besan", "Annapoorna Mills", "500 g", 65, 75, "🌾"),
        ("Idli Rava", "Annapoorna Mills", "1 kg", 69, 79, "🍚"),
        ("Brown Rice", "Annapoorna Mills", "1 kg", 135, 155, "🍚"),
        ("Poha Thick", "Annapoorna Mills", "500 g", 45, 52, "🍛"),
    ]),
    ("masala-oil", "Masala, Oil & More", "🫙", [
        ("Sunflower Oil", "Godhuli Oils", "1 L", 155, 175, "🫙"),
        ("Groundnut Oil", "Godhuli Oils", "1 L", 199, 225, "🫙"),
        ("Coconut Oil", "Godhuli Oils", "500 ml", 135, 150, "🥥"),
        ("Turmeric Powder", "Spice Route", "200 g", 55, 65, "🟡"),
        ("Red Chilli Powder", "Spice Route", "200 g", 85, 95, "🌶️"),
        ("Garam Masala", "Spice Route", "100 g", 79, 89, "🧂"),
        ("Sambar Powder", "Spice Route", "200 g", 89, 99, "🍲"),
        ("Rasam Powder", "Spice Route", "100 g", 55, 60, "🍲"),
        ("Iodised Salt", "Spice Route", "1 kg", 28, 30, "🧂"),
        ("Sugar", "Godhuli Oils", "1 kg", 52, 58, "🍬"),
        ("Tomato Ketchup", "Sunpatch", "950 g", 129, 145, "🍅"),
        ("Mango Pickle", "Udupi Kitchen", "300 g", 99, 115, "🥭"),
        ("Tamarind", "Spice Route", "250 g", 59, 69, "🫘"),
    ]),
    ("sweet-tooth", "Sweet Tooth", "🍫", [
        ("Milk Chocolate Bar", "Cocoa Lane", "50 g", 50, 55, "🍫"),
        ("Dark Chocolate 70%", "Cocoa Lane", "80 g", 165, 185, "🍫"),
        ("Mysore Pak", "Udupi Kitchen", "250 g", 165, 180, "🟨"),
        ("Gulab Jamun Tin", "Udupi Kitchen", "1 kg", 199, 230, "🟤"),
        ("Vanilla Ice Cream", "Kaveri Dairy", "700 ml", 175, 190, "🍦"),
        ("Chocolate Ice Cream", "Kaveri Dairy", "700 ml", 185, 199, "🍨"),
        ("Kulfi Malai", "Kaveri Dairy", "4 pcs", 120, 130, "🍡"),
        ("Fruit Gummies", "Cocoa Lane", "100 g", 75, 85, "🍬"),
        ("Coconut Barfi", "Udupi Kitchen", "200 g", 125, 140, "⬜"),
        ("Chocolate Wafers", "Cocoa Lane", "75 g", 40, 45, "🧇"),
        ("Rasgulla Tin", "Udupi Kitchen", "1 kg", 199, 230, "⚪"),
        ("Brownie", "Basavanagudi Bakes", "2 pcs", 99, 110, "🟫"),
    ]),
    ("tea-coffee", "Tea, Coffee & Health Drinks", "☕", [
        ("Filter Coffee Powder", "Chikmagalur Estates", "500 g", 289, 320, "☕"),
        ("Instant Coffee", "Brewline", "100 g", 245, 270, "☕"),
        ("Assam Tea", "Brewline", "500 g", 269, 299, "🍵"),
        ("Green Tea Bags", "Brewline", "25 bags", 145, 165, "🍵"),
        ("Masala Chai Mix", "Brewline", "250 g", 165, 180, "🫖"),
        ("Malt Health Drink", "Morning Mill", "500 g", 249, 275, "🥤"),
        ("Cocoa Drink Powder", "Cocoa Lane", "400 g", 219, 240, "🍫"),
        ("Coffee Beans Medium Roast", "Chikmagalur Estates", "250 g", 399, 450, "🫘"),
        ("Chamomile Tea", "Brewline", "20 bags", 199, 225, "🌼"),
        ("Badam Milk Mix", "Kaveri Dairy", "200 g", 129, 145, "🥛"),
        ("Lemon Ginger Tea", "Brewline", "25 bags", 155, 175, "🍋"),
        ("Cold Brew Pack", "Chikmagalur Estates", "4 x 30 g", 299, 340, "🧊"),
    ]),
    ("bakery-biscuits", "Bakery & Biscuits", "🍪", [
        ("Butter Cookies", "Basavanagudi Bakes", "200 g", 99, 110, "🍪"),
        ("Marie Biscuits", "Basavanagudi Bakes", "250 g", 35, 40, "🍪"),
        ("Cream Sandwich Biscuits", "Basavanagudi Bakes", "120 g", 30, 30, "🍪"),
        ("Digestive Biscuits", "Morning Mill", "250 g", 75, 85, "🍪"),
        ("Rusk", "Basavanagudi Bakes", "300 g", 55, 60, "🍞"),
        ("Croissant", "Basavanagudi Bakes", "2 pcs", 89, 99, "🥐"),
        ("Pav Buns", "Basavanagudi Bakes", "6 pcs", 35, 40, "🍞"),
        ("Plum Cake", "Basavanagudi Bakes", "300 g", 175, 199, "🍰"),
        ("Chocolate Chip Cookies", "Cocoa Lane", "150 g", 89, 99, "🍪"),
        ("Salted Crackers", "Morning Mill", "200 g", 40, 45, "🧂"),
        ("Coconut Cookies", "Basavanagudi Bakes", "200 g", 65, 75, "🥥"),
        ("Garlic Bread", "Basavanagudi Bakes", "1 pc", 79, 89, "🥖"),
    ]),
    ("cleaning-essentials", "Cleaning Essentials", "🧽", [
        ("Dishwash Liquid", "Shuddhi Home", "500 ml", 99, 110, "🧴"),
        ("Dishwash Bar", "Shuddhi Home", "3 x 200 g", 55, 60, "🧼"),
        ("Detergent Powder", "Shuddhi Home", "1 kg", 129, 145, "🧺"),
        ("Liquid Detergent", "Shuddhi Home", "1 L", 199, 225, "🧴"),
        ("Floor Cleaner", "Shuddhi Home", "1 L", 179, 199, "🧹"),
        ("Toilet Cleaner", "Shuddhi Home", "500 ml", 95, 105, "🚽"),
        ("Glass Cleaner", "Shuddhi Home", "500 ml", 99, 115, "🪟"),
        ("Scrub Sponges", "Shuddhi Home", "3 pcs", 65, 75, "🧽"),
        ("Garbage Bags", "Shuddhi Home", "30 pcs", 89, 99, "🗑️"),
        ("Kitchen Towels", "Shuddhi Home", "2 rolls", 99, 115, "🧻"),
        ("Toilet Rolls", "Shuddhi Home", "4 rolls", 149, 170, "🧻"),
        ("Mosquito Repellent", "Shuddhi Home", "45 nights", 85, 95, "🦟"),
    ]),
    ("personal-care", "Personal Care", "🧴", [
        ("Neem Face Wash", "Vana Botanics", "100 ml", 149, 170, "🧴"),
        ("Sandal Soap", "Vana Botanics", "3 x 125 g", 135, 150, "🧼"),
        ("Herbal Shampoo", "Vana Botanics", "340 ml", 245, 275, "🧴"),
        ("Coconut Hair Oil", "Vana Botanics", "300 ml", 149, 165, "🥥"),
        ("Toothpaste", "Vana Botanics", "150 g", 99, 110, "🪥"),
        ("Toothbrush Soft", "Vana Botanics", "2 pcs", 79, 90, "🪥"),
        ("Body Lotion", "Vana Botanics", "400 ml", 299, 340, "🧴"),
        ("Sunscreen SPF 50", "Vana Botanics", "50 g", 349, 399, "☀️"),
        ("Hand Wash", "Vana Botanics", "250 ml", 89, 99, "🧼"),
        ("Deodorant", "Vana Botanics", "150 ml", 199, 225, "🌬️"),
        ("Lip Balm", "Vana Botanics", "4.5 g", 99, 110, "💄"),
        ("Cotton Buds", "Vana Botanics", "100 pcs", 45, 50, "🦯"),
    ]),
]

# Short ID prefix per category, e.g. "db-toned-milk".
PREFIXES = {
    "fruits-vegetables": "fv", "dairy-bread-eggs": "db", "snacks-munchies": "sm",
    "cold-drinks-juices": "cd", "breakfast-instant": "bi", "atta-rice-dal": "ar",
    "masala-oil": "mo", "sweet-tooth": "st", "tea-coffee": "tc",
    "bakery-biscuits": "bb", "cleaning-essentials": "ce", "personal-care": "pc",
}


def slug(s: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", s.lower()).strip("-")


def q(s: str) -> str:
    return "'" + s.replace("'", "''") + "'"


def products():
    for cat_id, _, _, items in CATALOG:
        for name, brand, unit, price, mrp, emoji in items:
            yield {
                "id": f"{PREFIXES[cat_id]}-{slug(name)}",
                "category_id": cat_id, "name": name, "brand": brand, "unit": unit,
                "price": price * 100, "mrp": mrp * 100, "emoji": emoji,
            }


# Home-page sections, in display order, and the categories in each.
SECTIONS = [
    ("Grocery & Kitchen", ["fruits-vegetables", "dairy-bread-eggs", "atta-rice-dal", "masala-oil", "breakfast-instant", "bakery-biscuits"]),
    ("Snacks & Drinks", ["snacks-munchies", "cold-drinks-juices", "sweet-tooth", "tea-coffee"]),
    ("Household Essentials", ["cleaning-essentials"]),
    ("Beauty & Personal Care", ["personal-care"]),
]

# Subcategories per category: (name, emoji, blurb, [product names]). Every
# product appears exactly once; product_details() checks that.
SUBCATEGORIES = {
    "fruits-vegetables": [
        ("Fresh Fruits", "🍎", "Sweet, ripe and picked for the day.", ["Robusta Banana", "Shimla Apple", "Nagpur Orange", "Alphonso Mango", "Green Grapes", "Tender Coconut"]),
        ("Fresh Vegetables", "🥔", "Everyday vegetables, sorted and fresh.", ["Hybrid Tomato", "Onion", "Potato", "Carrot (Ooty)", "Cucumber"]),
        ("Leafy, Herbs & Exotics", "🌿", "Greens and exotics for salads and garnish.", ["Coriander Leaves", "Broccoli"]),
    ],
    "dairy-bread-eggs": [
        ("Milk", "🥛", "Fresh pasteurised milk, delivered chilled.", ["Toned Milk", "Full Cream Milk", "Buttermilk"]),
        ("Curd & Yogurt", "🥣", "Thick, set and naturally creamy.", ["Fresh Curd", "Greek Yogurt"]),
        ("Butter, Ghee & Paneer", "🧈", "Rich dairy for cooking and spreading.", ["Salted Butter", "Paneer", "Ghee", "Cheese Slices"]),
        ("Bread & Eggs", "🍞", "Breakfast basics, baked and laid fresh.", ["Whole Wheat Bread", "Milk Bread", "Brown Eggs", "White Eggs"]),
    ],
    "snacks-munchies": [
        ("Chips & Crisps", "🥔", "Crunchy, salty and impossible to share.", ["Salted Potato Chips", "Masala Potato Chips", "Banana Chips", "Nacho Chips"]),
        ("Namkeen", "🥜", "Classic Indian tea-time munchies.", ["Mixture Namkeen", "Bhujia Sev", "Khakhra Methi", "Roasted Peanuts"]),
        ("Healthy Snacks", "🌱", "Lighter bites with real ingredients.", ["Makhana Peri Peri", "Trail Mix"]),
        ("Popcorn & Pretzels", "🍿", "Movie-night favourites.", ["Butter Popcorn", "Pretzels"]),
    ],
    "cold-drinks-juices": [
        ("Soft Drinks", "🥤", "Chilled fizz for any time of day.", ["Cola", "Lemon Soda", "Orange Fizz", "Energy Drink"]),
        ("Juices", "🧃", "Fruit drinks and natural refreshers.", ["Mango Drink", "Mixed Fruit Juice", "Coconut Water"]),
        ("Iced Coffee & Tea", "🧋", "Ready-to-drink cafe classics.", ["Cold Coffee", "Iced Tea Peach"]),
        ("Water & Desi Drinks", "💧", "Packaged water and traditional coolers.", ["Packaged Water", "Jaljeera", "Rose Milk"]),
    ],
    "breakfast-instant": [
        ("Cereals & Oats", "🥣", "A quick, wholesome start to the day.", ["Corn Flakes", "Rolled Oats", "Muesli Fruit & Nut"]),
        ("Noodles & Pasta", "🍜", "Ready in minutes, loved by everyone.", ["Masala Instant Noodles", "Hakka Noodles", "Pasta Penne"]),
        ("Ready Mixes & Batter", "🫓", "South Indian breakfasts without the prep.", ["Rava Idli Mix", "Dosa Batter", "Upma Mix", "Ready Poha"]),
        ("Spreads & Honey", "🍯", "For toast, parathas and everything in between.", ["Peanut Butter Crunchy", "Mixed Fruit Jam", "Honey"]),
    ],
    "atta-rice-dal": [
        ("Atta & Flours", "🌾", "Stone-ground flours for rotis and more.", ["Whole Wheat Atta", "Ragi Flour", "Besan", "Idli Rava"]),
        ("Rice & Poha", "🍚", "Everyday rice and flattened rice.", ["Sona Masoori Rice", "Basmati Rice", "Brown Rice", "Poha Thick"]),
        ("Dals & Pulses", "🫘", "Protein-rich staples for every meal.", ["Toor Dal", "Moong Dal", "Chana Dal", "Rajma"]),
    ],
    "masala-oil": [
        ("Edible Oils", "🫒", "Cooking oils for frying, tempering and more.", ["Sunflower Oil", "Groundnut Oil", "Coconut Oil"]),
        ("Spices & Masalas", "🌶️", "Whole flavour, ground and blended.", ["Turmeric Powder", "Red Chilli Powder", "Garam Masala", "Sambar Powder", "Rasam Powder"]),
        ("Salt, Sugar & Tamarind", "🧂", "Kitchen essentials you reach for daily.", ["Iodised Salt", "Sugar", "Tamarind"]),
        ("Sauces & Pickles", "🥫", "Tangy, spicy sides for every plate.", ["Tomato Ketchup", "Mango Pickle"]),
    ],
    "sweet-tooth": [
        ("Chocolates", "🍫", "Smooth, rich and made for sharing.", ["Milk Chocolate Bar", "Dark Chocolate 70%", "Chocolate Wafers"]),
        ("Indian Sweets", "🍬", "Festive favourites, any day of the year.", ["Mysore Pak", "Gulab Jamun Tin", "Coconut Barfi", "Rasgulla Tin"]),
        ("Ice Creams & Frozen", "🍨", "Frozen treats delivered cold.", ["Vanilla Ice Cream", "Chocolate Ice Cream", "Kulfi Malai"]),
        ("Candies & Desserts", "🍮", "Little sweet somethings.", ["Fruit Gummies", "Brownie"]),
    ],
    "tea-coffee": [
        ("Coffee", "☕", "From filter decoction to cold brew.", ["Filter Coffee Powder", "Instant Coffee", "Coffee Beans Medium Roast", "Cold Brew Pack"]),
        ("Tea", "🍵", "Strong chai, green tea and calming infusions.", ["Assam Tea", "Green Tea Bags", "Masala Chai Mix", "Chamomile Tea", "Lemon Ginger Tea"]),
        ("Health Drinks", "💪", "Malted and nutty mixes for milk.", ["Malt Health Drink", "Cocoa Drink Powder", "Badam Milk Mix"]),
    ],
    "bakery-biscuits": [
        ("Cookies", "🍪", "Buttery, crumbly and freshly baked.", ["Butter Cookies", "Chocolate Chip Cookies", "Coconut Cookies"]),
        ("Biscuits & Rusk", "🥠", "Tea-time partners for dunking.", ["Marie Biscuits", "Cream Sandwich Biscuits", "Digestive Biscuits", "Salted Crackers", "Rusk"]),
        ("Breads, Buns & Cakes", "🥐", "Soft bakes for breakfast and snacks.", ["Croissant", "Pav Buns", "Plum Cake", "Garlic Bread"]),
    ],
    "cleaning-essentials": [
        ("Dishwash", "🍽️", "Cuts grease, gentle on hands.", ["Dishwash Liquid", "Dishwash Bar", "Scrub Sponges"]),
        ("Laundry", "🧺", "Bright whites and fresh colours.", ["Detergent Powder", "Liquid Detergent"]),
        ("Home Cleaners", "🧽", "Sparkling floors, glass and bathrooms.", ["Floor Cleaner", "Toilet Cleaner", "Glass Cleaner", "Mosquito Repellent"]),
        ("Paper & Disposables", "🧻", "Rolls, towels and bags for the home.", ["Garbage Bags", "Kitchen Towels", "Toilet Rolls"]),
    ],
    "personal-care": [
        ("Bath & Body", "🧼", "Everyday care from head to toe.", ["Sandal Soap", "Body Lotion", "Hand Wash", "Deodorant"]),
        ("Face & Skin", "🧴", "Cleanse, protect and moisturise.", ["Neem Face Wash", "Sunscreen SPF 50", "Lip Balm"]),
        ("Hair Care", "💆", "Nourish and strengthen.", ["Herbal Shampoo", "Coconut Hair Oil"]),
        ("Oral Care & Hygiene", "🪥", "Fresh breath and daily hygiene.", ["Toothpaste", "Toothbrush Soft", "Cotton Buds"]),
    ],
}

# Per-category product facts shown on the product page:
# (shelf life, storage, max units per order).
CATEGORY_FACTS = {
    "fruits-vegetables": ("2-5 days", "Store in a cool, dry place; refrigerate after cutting", 4),
    "dairy-bread-eggs": ("2-7 days", "Keep refrigerated below 4 °C", 6),
    "snacks-munchies": ("3-6 months", "Store in a cool, dry place; reseal after opening", 10),
    "cold-drinks-juices": ("6-9 months", "Best served chilled; refrigerate after opening", 12),
    "breakfast-instant": ("6-12 months", "Store in an airtight container", 8),
    "atta-rice-dal": ("6-12 months", "Store in an airtight container away from moisture", 6),
    "masala-oil": ("9-12 months", "Store away from direct sunlight", 6),
    "sweet-tooth": ("1-9 months", "Store in a cool place; frozen items below -18 °C", 8),
    "tea-coffee": ("9-12 months", "Keep the pack tightly closed", 8),
    "bakery-biscuits": ("3 days to 6 months", "Store in a cool, dry place", 8),
    "cleaning-essentials": ("24-36 months", "Keep out of reach of children", 6),
    "personal-care": ("24-36 months", "Store below 30 °C, away from sunlight", 6),
}

# Everyday staples shown in the Bestsellers rail.
BESTSELLERS = {
    "Robusta Banana", "Hybrid Tomato", "Onion", "Potato", "Toned Milk", "Fresh Curd", "Brown Eggs",
    "Whole Wheat Bread", "Paneer", "Salted Potato Chips", "Cola", "Masala Instant Noodles",
    "Whole Wheat Atta", "Sona Masoori Rice", "Toor Dal", "Sunflower Oil", "Milk Chocolate Bar",
    "Filter Coffee Powder", "Marie Biscuits", "Dishwash Liquid", "Toothpaste", "Packaged Water",
}

# Local names people search by.
KEYWORDS = {
    "Robusta Banana": "kela fruit", "Shimla Apple": "seb fruit", "Nagpur Orange": "santra fruit",
    "Alphonso Mango": "aam hapus fruit", "Hybrid Tomato": "tamatar sabzi", "Onion": "pyaz pyaaz kanda sabzi",
    "Potato": "aloo batata sabzi", "Carrot (Ooty)": "gajar", "Cucumber": "kheera", "Coriander Leaves": "dhania kothimbir cilantro",
    "Tender Coconut": "nariyal elaneer", "Toned Milk": "doodh dudh", "Full Cream Milk": "doodh dudh",
    "Fresh Curd": "dahi yogurt", "Buttermilk": "chaas majjige", "Paneer": "cottage cheese", "Ghee": "desi ghee",
    "Brown Eggs": "anda", "White Eggs": "anda", "Whole Wheat Atta": "gehu flour aata", "Ragi Flour": "nachni finger millet",
    "Besan": "gram flour", "Toor Dal": "arhar tuvar lentils", "Moong Dal": "green gram lentils",
    "Chana Dal": "bengal gram lentils", "Rajma": "kidney beans", "Sugar": "cheeni shakkar", "Iodised Salt": "namak",
    "Turmeric Powder": "haldi", "Red Chilli Powder": "lal mirch", "Tamarind": "imli", "Masala Instant Noodles": "maggi noodles",
    "Rusk": "toast", "Pav Buns": "bun bread", "Detergent Powder": "washing powder surf", "Dishwash Bar": "vim soap",
    "Packaged Water": "bottle pani mineral", "Cola": "coke soft drink", "Toothpaste": "colgate paste",
    "Mosquito Repellent": "machar", "Jaljeera": "jal jeera", "Mysore Pak": "mithai sweet", "Coconut Barfi": "mithai sweet",
}


def sub_id(cat_id: str, name: str) -> str:
    return f"{PREFIXES[cat_id]}-{slug(name)}"


def product_details():
    """Yields catalog detail rows for every product, in catalog order."""
    by_name = {}
    for cat_id, subs in SUBCATEGORIES.items():
        for sname, _, blurb, names in subs:
            for n in names:
                if (cat_id, n) in by_name:
                    raise SystemExit(f"{n} is in two subcategories")
                by_name[(cat_id, n)] = (sub_id(cat_id, sname), sname, blurb)
    for p in products():
        key = (p["category_id"], p["name"])
        if key not in by_name:
            raise SystemExit(f"no subcategory for {key}")
        sid, sname, blurb = by_name[key]
        shelf, storage, max_q = CATEGORY_FACTS[p["category_id"]]
        h = int(hashlib.sha256(p["id"].encode()).hexdigest(), 16)
        best = p["name"] in BESTSELLERS
        yield {
            "id": p["id"], "subcategory_id": sid,
            "description": f"{p['name']} by {p['brand']}, {p['unit']}. {blurb} Packed at your nearest Squirtle store and delivered in minutes.",
            "highlights": [
                {"label": "Type", "value": sname}, {"label": "Unit", "value": p["unit"]},
                {"label": "Brand", "value": p["brand"]}, {"label": "Shelf life", "value": shelf},
                {"label": "Storage", "value": storage}, {"label": "Country of origin", "value": "India"},
            ],
            "max_per_order": max_q, "bestseller": best,
            "popularity": (90 if best else 0) + h % 10 + (h >> 8) % 40,
            "keywords": KEYWORDS.get(p["name"], ""),
        }

def stock_level(store_id: str, product_id: str) -> int:
    """Deterministic pseudo-random stock: mostly healthy, some low, a few out."""
    h = int(hashlib.sha256(f"{store_id}/{product_id}".encode()).hexdigest(), 16)
    bucket = h % 100
    if bucket < 4:
        return 0
    if bucket < 14:
        return 2 + h % 4  # 2-5: "only N left"
    return 12 + h % 49  # 12-60


HEADER = "-- Generated by scripts/gen_seed.py. Do not edit by hand.\n"


def write(path: Path, sql: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(HEADER + sql, encoding="utf-8", newline="\n")
    print(f"wrote {path.relative_to(ROOT)}")


def catalog_sql() -> str:
    lines = ["INSERT INTO categories (id, name, emoji, position) VALUES"]
    rows = [f"  ({q(c[0])}, {q(c[1])}, {q(c[2])}, {i})" for i, c in enumerate(CATALOG)]
    lines.append(",\n".join(rows) + ";\n")
    lines.append("INSERT INTO products (id, category_id, name, brand, unit, price_paise, mrp_paise, emoji) VALUES")
    rows = [
        f"  ({q(p['id'])}, {q(p['category_id'])}, {q(p['name'])}, {q(p['brand'])}, {q(p['unit'])}, "
        f"{p['price']}, {p['mrp']}, {q(p['emoji'])})"
        for p in products()
    ]
    lines.append(",\n".join(rows) + ";\n")
    return "\n".join(lines)


def catalog_details_sql() -> str:
    """Migration 0003: sections, subcategories and product details. Written as
    ALTER + UPDATE so databases seeded by 0002 upgrade in place."""
    out = [
        "ALTER TABLE categories ADD COLUMN section TEXT NOT NULL DEFAULT 'More';\n",
        "CREATE TABLE subcategories (\n"
        "    id          TEXT PRIMARY KEY,\n"
        "    category_id TEXT NOT NULL REFERENCES categories (id),\n"
        "    name        TEXT NOT NULL,\n"
        "    emoji       TEXT NOT NULL,\n"
        "    position    INT  NOT NULL\n"
        ");\n",
        "ALTER TABLE products\n"
        "    ADD COLUMN subcategory_id TEXT REFERENCES subcategories (id),\n"
        "    ADD COLUMN description    TEXT    NOT NULL DEFAULT '',\n"
        "    ADD COLUMN highlights     JSONB   NOT NULL DEFAULT '[]'::jsonb,\n"
        "    ADD COLUMN max_per_order  INT     NOT NULL DEFAULT 10 CHECK (max_per_order BETWEEN 1 AND 20),\n"
        "    ADD COLUMN popularity     INT     NOT NULL DEFAULT 0,\n"
        "    ADD COLUMN bestseller     BOOLEAN NOT NULL DEFAULT false,\n"
        "    ADD COLUMN keywords       TEXT    NOT NULL DEFAULT '';\n",
        "-- Search now also matches local names (\"pyaz\" finds onion).\n"
        "ALTER TABLE products DROP COLUMN search;\n"
        "ALTER TABLE products ADD COLUMN search TEXT GENERATED ALWAYS AS (lower(name || ' ' || brand || ' ' || keywords)) STORED;\n"
        "CREATE INDEX products_search_trgm_idx ON products USING gin (search gin_trgm_ops);\n"
        "CREATE INDEX products_subcategory_idx ON products (subcategory_id) WHERE active;\n",
    ]
    cases = []
    for section, cats in SECTIONS:
        for c in cats:
            cases.append(f"  WHEN {q(c)} THEN {q(section)}")
    out.append("UPDATE categories SET section = CASE id\n" + "\n".join(cases) + "\n  ELSE section END;\n")
    rows = []
    for cat_id, subs in SUBCATEGORIES.items():
        for i, (name, emoji, _, _) in enumerate(subs):
            rows.append(f"  ({q(sub_id(cat_id, name))}, {q(cat_id)}, {q(name)}, {q(emoji)}, {i})")
    out.append("INSERT INTO subcategories (id, category_id, name, emoji, position) VALUES\n" + ",\n".join(rows) + ";\n")
    rows = []
    for d in product_details():
        rows.append(
            f"  ({q(d['id'])}, {q(d['subcategory_id'])}, {q(d['description'])}, "
            f"{q(json.dumps(d['highlights'], ensure_ascii=False))}, {d['max_per_order']}, {d['popularity']}, "
            f"{'true' if d['bestseller'] else 'false'}, {q(d['keywords'])})"
        )
    out.append(
        "UPDATE products AS p SET subcategory_id = v.sub, description = v.descr, highlights = v.hl::jsonb,\n"
        "       max_per_order = v.max_q, popularity = v.pop, bestseller = v.best, keywords = v.kw\n"
        "FROM (VALUES\n" + ",\n".join(rows) + "\n) AS v (id, sub, descr, hl, max_q, pop, best, kw)\n"
        "WHERE p.id = v.id;\n"
    )
    return "\n".join(out)


CATALOG_DETAILS_DOWN = """DROP INDEX IF EXISTS products_subcategory_idx;
ALTER TABLE products DROP COLUMN search;
ALTER TABLE products ADD COLUMN search TEXT GENERATED ALWAYS AS (lower(name || ' ' || brand)) STORED;
CREATE INDEX products_search_trgm_idx ON products USING gin (search gin_trgm_ops);
ALTER TABLE products DROP COLUMN subcategory_id, DROP COLUMN description, DROP COLUMN highlights,
    DROP COLUMN max_per_order, DROP COLUMN popularity, DROP COLUMN bestseller, DROP COLUMN keywords;
DROP TABLE subcategories;
ALTER TABLE categories DROP COLUMN section;
"""


def stores_sql() -> str:
    rows = [
        f"  ({q(s[0])}, {q(s[1])}, {q(s[2])}, {s[3]}, {s[4]}, {s[5]})" for s in STORES
    ]
    return "INSERT INTO stores (id, name, address, lat, lng, radius_m) VALUES\n" + ",\n".join(rows) + ";\n"


def stock_rows() -> list[str]:
    return [
        f"  ({q(s[0])}, {q(p['id'])}, {stock_level(s[0], p['id'])})"
        for s in STORES for p in products()
    ]


def inventory_sql() -> str:
    return (
        stores_sql() + "\n"
        + "INSERT INTO stock (store_id, product_id, on_hand) VALUES\n"
        + ",\n".join(stock_rows()) + ";\n"
    )


def reset_stock_sql() -> str:
    return (
        "-- Restores seed stock levels. Refuses to run while holds are active,\n"
        "-- because on_hand must stay >= reserved.\n"
        "BEGIN;\n"
        "DO $$ BEGIN\n"
        "  IF EXISTS (SELECT 1 FROM reservations WHERE status = 'ACTIVE') THEN\n"
        "    RAISE EXCEPTION 'active holds exist; wait for them to expire or complete';\n"
        "  END IF;\n"
        "END $$;\n"
        "INSERT INTO stock (store_id, product_id, on_hand) VALUES\n"
        + ",\n".join(stock_rows())
        + "\nON CONFLICT (store_id, product_id) DO UPDATE SET on_hand = EXCLUDED.on_hand, reserved = 0, updated_at = now();\n"
        "COMMIT;\n"
    )


def fulfilment_sql() -> str:
    rows = []
    n = 0
    for s in STORES:
        for i in range(4):
            name = RIDER_NAMES[n]
            n += 1
            # Park riders a few metres apart around the store.
            lat = s[3] + (i - 1.5) * 0.0004
            lng = s[4] + ((i % 2) - 0.5) * 0.0004
            rows.append(
                f"  ({q(f'rider-{s[0][4:]}-{i + 1}')}, {q(s[0])}, {q(name)}, "
                f"{q(f'+91 90000 {n:05d}')}, {lat:.6f}, {lng:.6f}, {s[3]}, {s[4]})"
            )
    return (
        "INSERT INTO riders (id, store_id, name, phone, lat, lng, home_lat, home_lng) VALUES\n"
        + ",\n".join(rows) + ";\n"
    )


def main() -> None:
    write(ROOT / "services/catalog/migrations/0002_seed.up.sql", catalog_sql())
    write(ROOT / "services/catalog/migrations/0002_seed.down.sql", "DELETE FROM products;\nDELETE FROM categories;\n")
    write(ROOT / "services/catalog/migrations/0003_details.up.sql", catalog_details_sql())
    write(ROOT / "services/catalog/migrations/0003_details.down.sql", CATALOG_DETAILS_DOWN)
    write(ROOT / "services/inventory/migrations/0002_seed.up.sql", inventory_sql())
    write(ROOT / "services/inventory/migrations/0002_seed.down.sql", "DELETE FROM stock;\nDELETE FROM stores;\n")
    write(ROOT / "services/fulfilment/migrations/0002_seed.up.sql", fulfilment_sql())
    write(ROOT / "services/fulfilment/migrations/0002_seed.down.sql", "DELETE FROM riders;\n")
    write(ROOT / "deploy/seed/reset-stock.sql", reset_stock_sql())
    total = sum(len(c[3]) for c in CATALOG)
    print(f"{len(CATALOG)} categories, {total} products, {len(STORES)} stores")


if __name__ == "__main__":
    main()
