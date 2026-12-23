"""Overture place categories -> the labels of the model.

A label is a default category of Budgestify ("restaurants"), or one with the subcategory it could be split into
("restaurants/cafe"). backend/internal/ledger/categories.go names the subcategories.
"""
import re

# Finer than a default category: looked for in Overture's taxonomy (first match wins).
FINE = [
    ("groceries/bakery", r"bakery|patisserie|pastry"),
    ("groceries/butcher", r"butcher|meat_shop|fishmonger|seafood_market"),
    ("groceries/alcohol", r"liquor_store|wine_shop|beer_wine|wine_and_spirits"),
    ("groceries/convenience", r"convenience_store|^kiosk"),
    ("restaurants/fast_food", r"fast_food|burger_restaurant|sandwich_shop|chicken_wings"),
    ("restaurants/cafe", r"^cafe|coffee|tea_room|bubble_tea"),
    ("restaurants/bar", r"^bar$|(?<!juice)_bar$|pub$|brewery|lounge|nightlife|dance_club|winery"),
    ("transport/parking", r"parking"),
    ("transport/taxi", r"taxi_|ride_shar"),
    ("transport/car_repair", r"automotive_repair|auto_repair|tire_|car_wash|auto_body|auto_glass|oil_change|motorcycle_repair|vehicle_inspection|auto_parts|automotive_parts"),
    ("transport/car_rental", r"car_rental|car_sharing"),
    ("health/pharmacy", r"pharmacy|drugstore|drug_store"),
    ("health/dentist", r"dentist|dental|orthodont|endodont|periodont"),
    ("health/optician", r"optician|optometr|eye_care|eyewear|ophthalm|^vision"),
    ("leisure/sport", r"gym|fitness|yoga|pilates|martial_arts|swimming|sport_|sports_|climbing|golf|tennis|dance_school|sporting_goods|bike_shop|bicycle"),
    ("leisure/cinema", r"cinema|movie_theat|theatre|theater|music_venue|museum|concert_hall|opera_house"),
    ("leisure/books", r"book_?store|library|comic|newspaper_and_mag"),
    ("leisure/games", r"video_game|arcade|toy_store|hobby|board_game|gaming"),
    ("travel/hotel", r"hotel|motel|hostel|lodging|bed_and_breakfast|resort|^inn$|holiday_rental|guest_house|campground|rv_park|cottage|cabin"),
    ("travel/flights", r"airline|airport"),
    ("shopping/clothes", r"cloth|fashion|shoe|apparel|boutique|lingerie|jewel|accessor|tailor"),
    ("shopping/electronics", r"electronics|computer_store|mobile_phone_store|appliance|camera"),
    ("home/furniture", r"furniture|mattress|home_goods|lighting_store|kitchen_supply|home_decor|rugs"),
    ("home/diy", r"hardware|building_supply|home_improvement|paint_store|lumber|garden|nursery_and"),
    ("home/services", r"plumb|electrician|hvac|roof|locksmith|cleaning|pest_control|handyman|landscap|painter|contractor"),
    ("personal_care/hair", r"hair|barber"),
    ("personal_care/beauty", r"beauty|nail_salon|spa$|spas$|cosmetic|skin_care|massage|tattoo|waxing|tanning"),
    ("pets/vet", r"veterinar"),
    ("education/childcare", r"day_?care|preschool|child_care|kindergarten|nursery_school"),
    ("gifts/charity", r"charity|non_?profit"),
]
# The rest, from the taxonomy then the basic category.
COARSE = [
    ("insurance", r"insurance"),
    ("gifts", r"flowers_and_gifts|florist|gift_shop"),
    ("groceries", r"grocer|supermarket|delicatessen|cheese|food_and_beverage_store|farmers_market|superstore|warehouse_club"),
    ("restaurants", r"restaurant|eatery|smoothie|non_alcoholic_bev|food_truck|food_court|alcoholic_beverage|food_service|food_stand"),
    ("fuel", r"gas_station|fueling_station|ev_charging"),
    ("public_transport", r"train_station|public_transit|bus_station|metro_station|rail_facility|ferry"),
    ("transport", r"automotive|vehicle|auto_dealer|toll_station"),
    ("utilities", r"utility_provider|^public_utility"),
    ("internet_phone", r"telecommunications"),
    ("home", r"hardware_home|home_service|housing_or_property"),
    ("health", r"health|hospital|clinic|medical|medicine|surgery|diagnostics|physical_med|outpatient"),
    ("pets", r"animal_or_pet|animal_and_pet|pet_store"),
    ("leisure", r"books_music|toys_and|arts_crafts|amusement|gaming_venue|stadium|zoo|aquarium|casino|recreation|musical_instr|skating|art_gallery|bowling"),
    ("travel", r"travel_service|air_transport|travel_and"),
    ("personal_care", r"personal_or_beauty|personal_care|wellness_service"),
    ("shopping", r"department_store|discount_store|second_hand|specialty_store|shopping|office_supply"),
    ("taxes", r"government|courthouse|police"),
    ("education", r"school|college|education|tutoring|academy"),
]
FINE = [(l, re.compile(p)) for l, p in FINE]
COARSE = [(l, re.compile(p)) for l, p in COARSE]
IGNORE = {"event_or_party_service", "b2b_transportation_and_storage_service", "manufacturer", "supplier_or_distributor",
          "wholesaler", "farm", "b2b_service", "park", "historic_site"}


def label(basic, taxonomy):
    """The label of a place, or None for one a household does not pay."""
    if basic in IGNORE or basic.startswith("b2b_") or "worship" in basic:
        return None
    for s in (taxonomy or "", basic):
        for l, p in FINE:
            if p.search(s):
                return l
    for s in (taxonomy or "", basic):
        for l, p in COARSE:
            if p.search(s):
                return l
    return None
